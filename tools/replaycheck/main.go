// replaycheck builds the port and runs every headless replay in tools/replays, several at a time.
//
// Usage: go run ./tools/replaycheck -work=bin [-jobs=4] [-run=<name part>]
package main

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

type replayResult struct {
	failure string
	gaps    []string
	elapsed time.Duration
}

var gapLine = regexp.MustCompile(`(?i)script-gap|panic:`)

func main() {
	work := flag.String("work", "bin", "work directory that holds assets")
	jobs := flag.Int("jobs", 4, "replays run at the same time")
	run := flag.String("run", "", "only run cases whose name contains this text; separate several with commas")
	limit := flag.Duration("limit", 3*time.Minute, "longest time one replay may run")
	out := flag.String("out", "bin/replaycheck", "directory for logs and the test binary")
	flag.Parse()
	files, err := filepath.Glob("tools/replays/*.json")
	if err != nil || len(files) == 0 {
		log.Fatalf("tools/replays holds no replays: %v", err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	game := filepath.Join(*out, "redust"+suffix)
	if output, err := exec.Command("go", "build", "-o", game, ".").CombinedOutput(); err != nil {
		log.Fatalf("build: %v\n%s", err, output)
	}
	var selected []string
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if slices.ContainsFunc(strings.Split(*run, ","), func(part string) bool { return strings.Contains(name, part) }) {
			selected = append(selected, name)
		}
	}
	results := make([]replayResult, len(selected))
	slots, group := make(chan struct{}, max(*jobs, 1)), sync.WaitGroup{}
	for index, name := range selected {
		group.Add(1)
		go func() {
			defer group.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			results[index] = runCase(name, game, *work, *out, *limit)
		}()
	}
	group.Wait()
	failed := 0
	for index, result := range results {
		verdict := "ok  "
		if result.failure != "" || len(result.gaps) > 0 {
			verdict = "FAIL"
			failed++
		}
		fmt.Printf("%s %-28s %5.1fs %s\n", verdict, selected[index], result.elapsed.Seconds(), result.failure)
		for _, gap := range result.gaps {
			fmt.Printf("       %s\n", gap)
		}
	}
	fmt.Printf("%d of %d replays passed\n", len(results)-failed, len(results))
	if failed > 0 {
		os.Exit(1)
	}
}

func runCase(name, game, work, out string, limit time.Duration) replayResult {
	started := time.Now()
	var output bytes.Buffer
	timed, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := exec.CommandContext(timed, game, "-work="+work, "-silent-script=tools/replays/"+name+".json")
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	result := replayResult{elapsed: time.Since(started)}
	if writeErr := os.WriteFile(filepath.Join(out, name+".log"), output.Bytes(), 0o644); writeErr != nil {
		result.failure = writeErr.Error()
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if timed.Err() != nil {
		result.failure = fmt.Sprintf("still running after %v: %s", limit, strings.TrimSpace(lines[len(lines)-1]))
	} else if err != nil {
		result.failure = fmt.Sprintf("%v: %s", err, strings.TrimSpace(lines[len(lines)-1]))
	}
	seen := map[string]bool{}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if len(line) > 20 {
			line = line[20:]
		}
		if !gapLine.MatchString(line) || seen[line] {
			continue
		}
		seen[line] = true
		result.gaps = append(result.gaps, line)
	}
	return result
}
