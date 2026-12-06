package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultCNBAPIBase = "https://api.cnb.cool"
	defaultCNBWebBase = "https://cnb.cool"
	metaReleaseTag    = "latest-meta"
)

type cnbClient struct {
	apiBase    string
	webBase    string
	token      string
	httpClient *http.Client
}

type cnbReleaseAsset struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	Path string `json:"path,omitempty"`
}

type cnbRelease struct {
	ID           string            `json:"id"`
	TagName      string            `json:"tag_name"`
	Name         string            `json:"name"`
	Body         string            `json:"body"`
	Draft        bool              `json:"draft"`
	Prerelease   bool              `json:"prerelease"`
	PublishedAt  string            `json:"published_at"`
	CreatedAt    string            `json:"created_at"`
	Assets       []cnbReleaseAsset `json:"assets"`
}

type manifestAsset struct {
	Name               string `json:"name"`
	Size               int64  `json:"size"`
	BrowserDownloadURL string `json:"browser_download_url"`
}

type manifestRelease struct {
	TagName     string          `json:"tag_name"`
	Name        string          `json:"name"`
	Body        string          `json:"body"`
	Draft       bool            `json:"draft"`
	Prerelease  bool            `json:"prerelease"`
	PublishedAt string          `json:"published_at"`
	HTMLURL     string          `json:"html_url"`
	Assets      []manifestAsset `json:"assets"`
}

func (c *cnbClient) doAPI(ctx context.Context, method, endpoint string, body any) (int, []byte, error) {
	var bodyReader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.cnb.api+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, respBytes, nil
}

func (c *cnbClient) getReleaseByTag(ctx context.Context, repo, tag string) (cnbRelease, bool, error) {
	endpoint := fmt.Sprintf("%s/%s/-/releases/tags/%s", c.apiBase, repo, url.PathEscape(tag))
	code, raw, err := c.doAPI(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return cnbRelease{}, false, err
	}
	if code == http.StatusNotFound {
		return cnbRelease{}, false, nil
	}
	if code < 200 || code >= 300 {
		return cnbRelease{}, false, fmt.Errorf("GET %s failed (HTTP %d): %s", endpoint, code, strings.TrimSpace(string(raw)))
	}
	var rel cnbRelease
	if err := json.Unmarshal(raw, &rel); err != nil {
		return cnbRelease{}, false, err
	}
	return rel, true, nil
}

func (c *cnbClient) ensureRelease(ctx context.Context, repo, tag, name, body, targetCommitish string, prerelease bool, makeLatest string) (cnbRelease, error) {
	existing, found, err := c.getReleaseByTag(ctx, repo, tag)
	if err != nil {
		return cnbRelease{}, err
	}
	if found {
		patchURL := fmt.Sprintf("%s/%s/-/releases/%s", c.apiBase, repo, url.PathEscape(existing.ID))
		patchPayload := map[string]any{
			"name":        name,
			"body":        body,
			"draft":       false,
			"prerelease":  prerelease,
			"make_latest": makeLatest,
		}
		code, raw, err := c.doAPI(ctx, http.MethodPatch, patchURL, patchPayload)
		if err != nil {
			return cnbRelease{}, err
		}
		if code >= 200 && code < 300 {
			var updated cnbRelease
			if json.Unmarshal(raw, &updated) == nil && updated.ID != "" {
				return updated, nil
			}
		}
		return existing, nil
	}

	createURL := fmt.Sprintf("%s/%s/-/releases", c.apiBase, repo)
	payload := map[string]any{
		"tag_name":    tag,
		"name":        name,
		"body":        body,
		"draft":       false,
		"prerelease":  prerelease,
		"make_latest": makeLatest,
	}
	if strings.TrimSpace(targetCommitish) != "" {
		payload["target_commitish"] = strings.TrimSpace(targetCommitish)
	}
	code, raw, err := c.doAPI(ctx, http.MethodPost, createURL, payload)
	if err != nil {
		return cnbRelease{}, err
	}
	if code < 200 || code >= 300 {
		return cnbRelease{}, fmt.Errorf("POST %s failed (HTTP %d): %s", createURL, code, strings.TrimSpace(string(raw)))
	}
	var created cnbRelease
	if err := json.Unmarshal(raw, &created); err != nil {
		return cnbRelease{}, err
	}
	if created.ID == "" {
		// Re-fetch by tag if create response omitted id.
		refetched, ok, rerr := c.getReleaseByTag(ctx, repo, tag)
		if rerr != nil || !ok {
			return cnbRelease{}, fmt.Errorf("created release %s but could not resolve id", tag)
		}
		return refetched, nil
	}
	return created, nil
}

func (c *cnbClient) uploadAssetBytes(ctx context.Context, repo, releaseID, assetName string, data []byte) error {
	return c.uploadAssetReader(ctx, repo, releaseID, assetName, int64(len(data)), bytes.NewReader(data))
}

func (c *cnbClient) uploadAssetFile(ctx context.Context, repo, releaseID, filePath string) (manifestAsset, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return manifestAsset{}, err
	}
	f, err := os.Open(filePath)
	if err != nil {
		return manifestAsset{}, err
	}
	defer f.Close()
	name := filepath.Base(filePath)
	if err := c.uploadAssetReader(ctx, repo, releaseID, name, info.Size(), f); err != nil {
		return manifestAsset{}, err
	}
	return manifestAsset{Name: name, Size: info.Size()}, nil
}

func (c *cnbClient) uploadAssetReader(ctx context.Context, repo, releaseID, assetName string, size int64, r io.Reader) error {
	// Step 1: Request presigned COS upload URL & verify URL.
	reqURL := fmt.Sprintf("%s/%s/-/releases/%s/asset-upload-url", c.apiBase, repo, url.PathEscape(releaseID))
	code, raw, err := c.doAPI(ctx, http.MethodPost, reqURL, map[string]any{
		"asset_name": assetName,
		"size":       size,
		"overwrite":  true,
		"ttl":        0,
	})
	if err != nil {
		return err
	}
	if code < 200 || code >= 300 {
		return fmt.Errorf("asset-upload-url for %s failed (HTTP %d): %s", assetName, code, strings.TrimSpace(string(raw)))
	}
	var ticket struct {
		UploadURL string `json:"upload_url"`
		VerifyURL string `json:"verify_url"`
	}
	if err := json.Unmarshal(raw, &ticket); err != nil {
		return fmt.Errorf("decode upload ticket for %s: %w", assetName, err)
	}
	if ticket.UploadURL == "" || ticket.VerifyURL == "" {
		return fmt.Errorf("empty upload_url or verify_url for %s", assetName)
	}

	// Step 2: PUT raw bytes to presigned COS URL (no Authorization header).
	putReq, err := http.NewRequestWithContext(ctx, http.MethodPut, ticket.UploadURL, r)
	if err != nil {
		return err
	}
	putReq.ContentLength = size
	putReq.Header.Set("Content-Type", "application/octet-stream")
	putResp, err := c.httpClient.Do(putReq)
	if err != nil {
		return fmt.Errorf("upload bytes for %s: %w", assetName, err)
	}
	putBody, _ := io.ReadAll(io.LimitReader(putResp.Body, 8<<10))
	_ = putResp.Body.Close()
	if putResp.StatusCode < 200 || putResp.StatusCode >= 300 {
		return fmt.Errorf("COS PUT for %s failed (HTTP %d): %s", assetName, putResp.StatusCode, strings.TrimSpace(string(putBody)))
	}

	// Step 3: Confirm upload via verify_url (handles relative or absolute verify_url).
	verifyURL := ticket.VerifyURL
	if strings.HasPrefix(verifyURL, "/") {
		verifyURL = strings.TrimRight(c.apiBase, "/") + verifyURL
	}
	vCode, vRaw, err := c.doAPI(ctx, http.MethodPost, verifyURL, nil)
	if err != nil {
		return fmt.Errorf("confirm upload for %s: %w", assetName, err)
	}
	if vCode < 200 || vCode >= 300 {
		return fmt.Errorf("confirm upload for %s failed (HTTP %d): %s", assetName, vCode, strings.TrimSpace(string(vRaw)))
	}
	return nil
}

func (c *cnbClient) listReleases(ctx context.Context, repo string) ([]cnbRelease, error) {
	endpoint := fmt.Sprintf("%s/%s/-/releases?page=1&page_size=20", c.apiBase, repo)
	code, raw, err := c.doAPI(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	if code < 200 || code >= 300 {
		return nil, fmt.Errorf("list releases failed (HTTP %d): %s", code, strings.TrimSpace(string(raw)))
	}
	var list []cnbRelease
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	return list, nil
}

func (c *cnbClient) toManifestRelease(repo string, rel cnbRelease) manifestRelease {
	pubAt := rel.PublishedAt
	if pubAt == "" {
		pubAt = rel.CreatedAt
	}
	if pubAt == "" {
		pubAt = time.Now().UTC().Format(time.RFC3339)
	}
	web := strings.TrimRight(c.webBase, "/")
	out := manifestRelease{
		TagName:     rel.TagName,
		Name:        rel.Name,
		Body:        rel.Body,
		Draft:       rel.Draft,
		Prerelease:  rel.Prerelease,
		PublishedAt: pubAt,
		HTMLURL:     fmt.Sprintf("%s/%s/-/releases/tag/%s", web, repo, url.PathEscape(rel.TagName)),
		Assets:      make([]manifestAsset, 0, len(rel.Assets)),
	}
	for _, a := range rel.Assets {
		out.Assets = append(out.Assets, manifestAsset{
			Name:               a.Name,
			Size:               a.Size,
			BrowserDownloadURL: fmt.Sprintf("%s/%s/-/releases/download/%s/%s", web, repo, url.PathEscape(rel.TagName), url.PathEscape(a.Name)),
		})
	}
	return out
}

func (c *cnbClient) syncRelease(ctx context.Context, repo, tag, name, body, targetCommitish string, prerelease bool, files []string, updateLatest bool) error {
	makeLatest := "true"
	if prerelease {
		makeLatest = "false"
	}
	rel, err := c.ensureRelease(ctx, repo, tag, name, body, targetCommitish, prerelease, makeLatest)
	if err != nil {
		return fmt.Errorf("ensure release %s: %w", tag, err)
	}
	if len(files) > 0 {
		uploaded := make([]cnbReleaseAsset, 0, len(files))
		for _, fp := range files {
			asset, err := c.uploadAssetFile(ctx, repo, rel.ID, fp)
			if err != nil {
				return fmt.Errorf("upload asset %s: %w", filepath.Base(fp), err)
			}
			uploaded = append(uploaded, cnbReleaseAsset{Name: asset.Name, Size: asset.Size})
			fmt.Printf("Uploaded to CNB %s: %s (%d bytes)\n", tag, asset.Name, asset.Size)
		}
		rel.Assets = uploaded
	} else {
		// Notes-only sync: preserve existing assets on this CNB release.
		if refreshed, ok, rerr := c.getReleaseByTag(ctx, repo, tag); rerr == nil && ok {
			rel.Assets = refreshed.Assets
		}
	}
	if !updateLatest {
		return nil
	}

	// Build anonymous public manifests (latest.json + releases.json) hosted on rolling tag latest-meta.
	rel.Name = name
	rel.Body = body
	currentManifest := c.toManifestRelease(repo, rel)

	allReleases, err := c.listReleases(ctx, repo)
	if err != nil {
		allReleases = []cnbRelease{rel}
	}
	manifests := make([]manifestRelease, 0, 10)
	seenCurrent := false
	for _, item := range allReleases {
		if item.Draft || item.TagName == metaReleaseTag || strings.HasPrefix(item.TagName, "runtime-deps-") {
			continue
		}
		if item.TagName == tag {
			manifests = append(manifests, currentManifest)
			seenCurrent = true
		} else {
			manifests = append(manifests, c.toManifestRelease(repo, item))
		}
		if len(manifests) >= 10 {
			break
		}
	}
	if !seenCurrent {
		manifests = append([]manifestRelease{currentManifest}, manifests...)
	}

	metaRel, err := c.ensureRelease(
		ctx, repo, metaReleaseTag,
		"AstralHub Update Metadata (Internal)",
		"Automated public update manifests (latest.json / releases.json) for AstralHub CNB update channel.",
		targetCommitish, true, "false",
	)
	if err != nil {
		return fmt.Errorf("ensure %s release: %w", metaReleaseTag, err)
	}

	releasesJSON, err := json.MarshalIndent(manifests, "", "  ")
	if err != nil {
		return err
	}
	if err := c.uploadAssetBytes(ctx, repo, metaRel.ID, "releases.json", releasesJSON); err != nil {
		return fmt.Errorf("upload releases.json: %w", err)
	}
	if !prerelease {
		latestJSON, err := json.MarshalIndent(currentManifest, "", "  ")
		if err != nil {
			return err
		}
		if err := c.uploadAssetBytes(ctx, repo, metaRel.ID, "latest.json", latestJSON); err != nil {
			return fmt.Errorf("upload latest.json: %w", err)
		}
		fmt.Printf("Updated CNB anonymous manifest: %s/%s/-/releases/download/%s/latest.json\n",
			strings.TrimRight(c.webBase, "/"), repo, metaReleaseTag)
	}
	return nil
}

func run() error {
	repo := flag.String("repo", "Yumouqianxia/AstralHub", "CNB repository slug (org/repo)")
	tag := flag.String("tag", "", "Release tag (e.g. v1.0.6)")
	name := flag.String("name", "", "Release title")
	notes := flag.String("notes", "", "Release notes text")
	notesFile := flag.String("notes-file", "", "Optional path to release notes markdown file")
	target := flag.String("target", "main", "Target commitish if tag does not exist yet")
	prerelease := flag.Bool("prerelease", false, "Mark release as prerelease")
	notesOnly := flag.Bool("notes-only", false, "Update release title/notes and manifests without re-uploading binary assets")
	updateLatest := flag.Bool("update-latest", true, "Update latest-meta/latest.json and releases.json")
	apiBase := flag.String("api-base", defaultCNBAPIBase, "CNB OpenAPI base URL")
	webBase := flag.String("web-base", defaultCNBWebBase, "CNB web base URL")
	flag.Parse()

	token := strings.TrimSpace(os.Getenv("CNB_TOKEN"))
	if token == "" {
		return errors.New("CNB_TOKEN environment variable is required")
	}
	if strings.TrimSpace(*tag) == "" {
		return errors.New("-tag is required")
	}
	files := flag.Args()
	if len(files) == 0 && !*notesOnly {
		return errors.New("at least one asset file path must be passed as positional arguments (or use -notes-only)")
	}
	relNotes := *notes
	if strings.TrimSpace(*notesFile) != "" {
		raw, err := os.ReadFile(strings.TrimSpace(*notesFile))
		if err != nil {
			return fmt.Errorf("read notes file: %w", err)
		}
		relNotes = string(raw)
	}
	relName := strings.TrimSpace(*name)
	if relName == "" {
		relName = "星枢 · AstralHub " + strings.TrimSpace(*tag)
	}

	client := &cnbClient{
		apiBase: strings.TrimRight(strings.TrimSpace(*apiBase), "/"),
		webBase: strings.TrimRight(strings.TrimSpace(*webBase), "/"),
		token:   token,
		httpClient: &http.Client{
			Timeout: 10 * time.Minute,
		},
	}
	return client.syncRelease(
		context.Background(),
		strings.Trim(strings.TrimSpace(*repo), "/"),
		strings.TrimSpace(*tag),
		relName,
		relNotes,
		strings.TrimSpace(*target),
		*prerelease,
		files,
		*updateLatest,
	)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "astralhub-cnb-sync error: %v\n", err)
		os.Exit(1)
	}
}
