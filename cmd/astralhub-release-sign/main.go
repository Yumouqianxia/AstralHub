package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = runKeygen(os.Args[2:])
	case "pubkey":
		err = runPubkey(os.Args[2:])
	case "sign":
		err = runSign(os.Args[2:])
	case "verify":
		err = runVerify(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "Usage:")
	fmt.Fprintln(os.Stderr, "  astralhub-release-sign keygen -out <private-key-file>")
	fmt.Fprintln(os.Stderr, "  astralhub-release-sign pubkey [-key <file>]")
	fmt.Fprintln(os.Stderr, "  astralhub-release-sign sign   [-key <file>] -in <installer.exe> [-out-dir <dir>]")
	fmt.Fprintln(os.Stderr, "  astralhub-release-sign verify -pub <base64-pub> -sums <SHA256SUMS.txt> -sig <SHA256SUMS.txt.sig> [-file <installer.exe>]")
}

func runKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	outPath := fs.String("out", "", "path to write the private signing key (single-line base64 seed)")
	force := fs.Bool("force", false, "overwrite existing key file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) == "" {
		return errors.New("-out is required")
	}
	if !*force {
		if _, err := os.Stat(*outPath); err == nil {
			return fmt.Errorf("key file already exists: %s (pass -force to overwrite)", *outPath)
		}
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	seedB64 := base64.StdEncoding.EncodeToString(priv.Seed())
	pubB64 := base64.StdEncoding.EncodeToString(pub)

	if err := os.MkdirAll(filepath.Dir(*outPath), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(*outPath, []byte(seedB64+"\n"), 0600); err != nil {
		return err
	}
	fmt.Printf("KEY_FILE=%s\n", *outPath)
	fmt.Printf("PUBLIC_KEY=%s\n", pubB64)
	return nil
}

func loadPrivateKey(keyFile string) (ed25519.PrivateKey, error) {
	var raw string
	if envKey := strings.TrimSpace(os.Getenv("ASTRALHUB_RELEASE_SIGNING_KEY")); envKey != "" && strings.TrimSpace(keyFile) == "" {
		raw = envKey
	} else if strings.TrimSpace(keyFile) != "" {
		b, err := os.ReadFile(keyFile)
		if err != nil {
			return nil, fmt.Errorf("read private key %s: %w", keyFile, err)
		}
		raw = strings.TrimSpace(string(b))
	} else {
		return nil, errors.New("provide -key <file> or set ASTRALHUB_RELEASE_SIGNING_KEY")
	}

	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		// Also accept hex-encoded 32-byte seed or 64-byte private key
		decoded, err = hex.DecodeString(raw)
		if err != nil {
			return nil, errors.New("private key must be base64 or hex encoded Ed25519 seed (32B) or private key (64B)")
		}
	}
	switch len(decoded) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	default:
		return nil, fmt.Errorf("unexpected private key length: %d bytes", len(decoded))
	}
}

func runPubkey(args []string) error {
	fs := flag.NewFlagSet("pubkey", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file (or use ASTRALHUB_RELEASE_SIGNING_KEY)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	priv, err := loadPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	pub := priv.Public().(ed25519.PublicKey)
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return nil
}

func runSign(args []string) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	keyFile := fs.String("key", "", "private key file (or use ASTRALHUB_RELEASE_SIGNING_KEY)")
	inPath := fs.String("in", "", "installer file to hash and sign")
	outDir := fs.String("out-dir", "", "output directory for SHA256SUMS.txt and SHA256SUMS.txt.sig (defaults to installer directory)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*inPath) == "" {
		return errors.New("-in is required")
	}
	priv, err := loadPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	sumHex, err := sha256File(*inPath)
	if err != nil {
		return err
	}
	dir := strings.TrimSpace(*outDir)
	if dir == "" {
		dir = filepath.Dir(*inPath)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}

	assetName := filepath.Base(*inPath)
	sumsContent := []byte(fmt.Sprintf("%s  %s\n", sumHex, assetName))
	sig := ed25519.Sign(priv, sumsContent)
	sigContent := []byte(base64.StdEncoding.EncodeToString(sig) + "\n")

	// Self-verify immediately
	pub := priv.Public().(ed25519.PublicKey)
	if !ed25519.Verify(pub, sumsContent, sig) {
		return errors.New("internal self-verify failed")
	}

	sumsPath := filepath.Join(dir, "SHA256SUMS.txt")
	sigPath := filepath.Join(dir, "SHA256SUMS.txt.sig")
	if err := os.WriteFile(sumsPath, sumsContent, 0644); err != nil {
		return err
	}
	if err := os.WriteFile(sigPath, sigContent, 0644); err != nil {
		return err
	}

	fmt.Printf("SHA256=%s\n", sumHex)
	fmt.Printf("SUMS_FILE=%s\n", sumsPath)
	fmt.Printf("SIG_FILE=%s\n", sigPath)
	fmt.Printf("PUBLIC_KEY=%s\n", base64.StdEncoding.EncodeToString(pub))
	return nil
}

func runVerify(args []string) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	pubB64 := fs.String("pub", "", "base64 Ed25519 public key")
	sumsPath := fs.String("sums", "", "path to SHA256SUMS.txt")
	sigPath := fs.String("sig", "", "path to SHA256SUMS.txt.sig")
	filePath := fs.String("file", "", "optional installer file to verify against SHA256SUMS.txt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(*pubB64))
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return errors.New("invalid -pub base64 Ed25519 public key")
	}
	sumsBytes, err := os.ReadFile(*sumsPath)
	if err != nil {
		return err
	}
	sigRaw, err := os.ReadFile(*sigPath)
	if err != nil {
		return err
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(sigRaw)))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return errors.New("invalid signature file format")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), sumsBytes, sig) {
		return errors.New("Ed25519 signature verification FAILED")
	}
	if strings.TrimSpace(*filePath) != "" {
		want, ok := parseSHA256FromSums(sumsBytes, filepath.Base(*filePath))
		if !ok {
			return fmt.Errorf("asset %s not listed in %s", filepath.Base(*filePath), *sumsPath)
		}
		got, err := sha256File(*filePath)
		if err != nil {
			return err
		}
		if !strings.EqualFold(got, want) {
			return fmt.Errorf("SHA-256 mismatch: got %s want %s", got, want)
		}
	}
	fmt.Println("VERIFIED OK")
	return nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func parseSHA256FromSums(sumsBytes []byte, assetName string) (string, bool) {
	sc := bufio.NewScanner(strings.NewReader(string(sumsBytes)))
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) >= 2 && len(fields[0]) == 64 {
			fname := strings.TrimPrefix(fields[1], "*")
			if strings.EqualFold(filepath.Base(fname), assetName) {
				return strings.ToLower(fields[0]), true
			}
		}
	}
	return "", false
}
