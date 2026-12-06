package main

import (
	"bufio"
	"context"
	"io"
	"os"
	"strings"
	"time"

	"astralhub.local/astralhub/internal/console"
)

// tailYottaLog tails new lines appended to yotta.log and forwards them into Hub's debug log stream
// (promoting explicit error/panic lines to warn) so users enabling Detailed Logs or exporting logs
// can inspect engine-level diagnostics in real time.
func tailYottaLog(ctx context.Context, path string, hub *console.Hub) {
	var offset int64
	if info, err := os.Stat(path); err == nil {
		// Start from the end of existing log so old sessions don't flood the live terminal;
		// full recent tail is still included in Export Logs.
		offset = info.Size()
	}
	ticker := time.NewTicker(900 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			info, err := os.Stat(path)
			if err != nil {
				continue
			}
			if info.Size() < offset {
				offset = 0
			}
			if info.Size() == offset {
				continue
			}
			f, err := os.Open(path)
			if err != nil {
				continue
			}
			if _, err := f.Seek(offset, io.SeekStart); err != nil {
				_ = f.Close()
				continue
			}
			reader := bufio.NewReaderSize(io.LimitReader(f, 64<<10), 16<<10)
			var readBytes int64
			for {
				line, err := reader.ReadString('\n')
				if len(line) > 0 {
					readBytes += int64(len(line))
					clean := strings.TrimSpace(line)
					if clean != "" {
						level := "debug"
						low := strings.ToLower(clean)
						if strings.Contains(low, "panic") || strings.Contains(low, "fatal") || strings.Contains(low, "err=") || strings.Contains(low, "error") {
							level = "warn"
						}
						hub.AddLog(level, "[Yotta引擎] "+clean)
					}
				}
				if err != nil {
					break
				}
			}
			offset += readBytes
			_ = f.Close()
		}
	}
}
