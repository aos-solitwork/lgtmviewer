package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// displayAddr turns a bare ":8642" into something clickable.
func displayAddr(addr string) string {
	if strings.HasPrefix(addr, ":") {
		return "localhost" + addr
	}
	return addr
}

func main() {
	addr := flag.String("addr", ":8081", "listen address")
	root := flag.String("root", ".", "directory to serve")
	light := flag.String("theme", "github", "chroma style for light mode")
	dark := flag.String("dark-theme", "github-dark", "chroma style for dark mode")
	maxDiff := flag.Int("max-diff-lines", 12000,
		"combined old+new line count above which the side-by-side view falls back to a unified diff")
	refresh := flag.Duration("refresh", 2*time.Second,
		"how often an open page checks for changes on disk; 0 turns checking off")
	flag.Parse()

	abs, err := filepath.Abs(*root)
	if err != nil {
		log.Fatalf("resolving root: %v", err)
	}
	if fi, err := os.Stat(abs); err != nil || !fi.IsDir() {
		log.Fatalf("root is not a directory: %s", abs)
	}

	srv, err := NewServer(abs, *light, *dark, *maxDiff, *refresh)
	if err != nil {
		log.Fatalf("starting: %v", err)
	}

	if srv.repo != nil {
		log.Printf("git repository: %s", srv.repo.Root)
	} else {
		log.Printf("no git repository found; change filter and diff view disabled")
	}
	log.Printf("serving %s on http://%s", abs, displayAddr(*addr))
	log.Fatal(http.ListenAndServe(*addr, srv))
}
