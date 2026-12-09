package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

const source = "https://www.unicode.org/Public/emoji/latest/emoji-test.txt"

func main() {
	if err := generate(); err != nil {
		log.Fatal(err)
	}
}

func generate() error {
	client := &http.Client{Timeout: 30 * time.Second}
	resp, err := fetch(client, source)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	var entries []string
	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line, _, _ := strings.Cut(scanner.Text(), "#")
		if strings.TrimSpace(line) == "" {
			continue
		}
		points, _, ok := strings.Cut(line, ";")
		if !ok {
			return fmt.Errorf("invalid emoji data line %q", line)
		}
		var entry strings.Builder
		for _, point := range strings.Fields(points) {
			cp, err := strconv.ParseInt(point, 16, 32)
			if err != nil {
				return err
			}
			entry.WriteRune(rune(cp))
		}
		entries = append(entries, entry.String())
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if len(entries) == 0 {
		return fmt.Errorf("no entries found in Unicode emoji data")
	}
	slices.Sort(entries)
	license, err := fetch(client, "https://www.unicode.org/license.txt")
	if err != nil {
		return err
	}
	defer func() { _ = license.Body.Close() }()
	notice, err := io.ReadAll(license.Body)
	if err != nil {
		return err
	}
	if err := os.WriteFile("LICENSE-UNICODE", notice, 0644); err != nil {
		return err
	}
	return os.WriteFile("emoji.txt", []byte(strings.Join(slices.Compact(entries), "\n")+"\n"), 0644)
}

func fetch(client *http.Client, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("fetch %s: %s", url, resp.Status)
	}
	return resp, nil
}
