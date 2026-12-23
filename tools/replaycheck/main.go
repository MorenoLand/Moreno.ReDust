// replaycheck builds the port, writes the saves the replays start from, and runs every
// headless replay in tools/replays/manifest.json, several at a time.
//
// Usage: go run ./tools/replaycheck -work=bin [-jobs=4] [-run=<name part>]
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

type replayCase struct {
	Name   string   `json:"name"`
	Save   []string `json:"save"`
	Replay string   `json:"replay"`
	Allow  []string `json:"allow"`
}

type replayResult struct {
	failure string
	gaps    []string
	elapsed time.Duration
}

var gapLine = regexp.MustCompile(`(?i)script-gap|unimplemented|panic:|decode warning|native status`)

func main() {
	work := flag.String("work", "bin", "work directory that holds assets")
	from := flag.String("from", "", "save the replay saves are derived from; empty is saves/ballsacks.rtd in the work directory")
	jobs := flag.Int("jobs", 4, "replays run at the same time")
	run := flag.String("run", "", "only run cases whose name contains this text; separate several with commas")
	limit := flag.Duration("limit", 3*time.Minute, "longest time one replay may run")
	out := flag.String("out", "bin/replaycheck", "directory for saves, logs and the test binaries")
	flag.Parse()
	if *from == "" {
		*from = filepath.Join(*work, "saves", "ballsacks.rtd")
	}
	data, err := os.ReadFile("tools/replays/manifest.json")
	if err != nil {
		log.Fatal(err)
	}
	var cases []replayCase
	if err := json.Unmarshal(data, &cases); err != nil {
		log.Fatalf("manifest: %v", err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	game, courtsave := filepath.Join(*out, "redust"+suffix), filepath.Join(*out, "courtsave"+suffix)
	for target, pkg := range map[string]string{game: ".", courtsave: "./tools/courtsave"} {
		if output, err := exec.Command("go", "build", "-o", target, pkg).CombinedOutput(); err != nil {
			log.Fatalf("build %s: %v\n%s", pkg, err, output)
		}
	}
	var selected []replayCase
	for _, entry := range cases {
		for _, part := range strings.Split(*run, ",") {
			if strings.Contains(entry.Name, part) {
				selected = append(selected, entry)
				break
			}
		}
	}
	results := make([]replayResult, len(selected))
	slots, group := make(chan struct{}, max(*jobs, 1)), sync.WaitGroup{}
	for index, entry := range selected {
		group.Add(1)
		go func() {
			defer group.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			results[index] = runCase(entry, game, courtsave, *work, *from, *out, *limit)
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
		fmt.Printf("%s %-28s %5.1fs %s\n", verdict, selected[index].Name, result.elapsed.Seconds(), result.failure)
		for _, gap := range result.gaps {
			fmt.Printf("       %s\n", gap)
		}
	}
	fmt.Printf("%d of %d replays passed\n", len(results)-failed, len(results))
	if failed > 0 {
		os.Exit(1)
	}
}

func runCase(entry replayCase, game, courtsave, work, from, out string, limit time.Duration) replayResult {
	started := time.Now()
	args := []string{"--silent", "--debug", "--work=" + work, "--silent-seed=1", "--silent-script=tools/replays/" + entry.Replay}
	if entry.Save != nil {
		savePath := filepath.Join(out, entry.Name+".save.json")
		if output, err := exec.Command(courtsave, append([]string{"-from=" + from, "-out=" + savePath}, entry.Save...)...).CombinedOutput(); err != nil {
			return replayResult{failure: fmt.Sprintf("save: %v %s", err, output)}
		}
		args = append(args, "--load="+savePath)
	}
	var output bytes.Buffer
	timed, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	command := exec.CommandContext(timed, game, args...)
	command.Stdout, command.Stderr = &output, &output
	err := command.Run()
	result := replayResult{elapsed: time.Since(started)}
	if writeErr := os.WriteFile(filepath.Join(out, entry.Name+".log"), output.Bytes(), 0o644); writeErr != nil {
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
		if !gapLine.MatchString(line) || seen[line] || allowed(line, entry.Allow) {
			continue
		}
		seen[line] = true
		result.gaps = append(result.gaps, line)
	}
	return result
}

func allowed(line string, allow []string) bool {
	for _, part := range allow {
		if strings.Contains(line, part) {
			return true
		}
	}
	return false
}
