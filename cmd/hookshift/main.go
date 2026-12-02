package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jason3012/webhook-simulator/internal/scenario"
	"github.com/jason3012/webhook-simulator/internal/spike"
	"github.com/jason3012/webhook-simulator/internal/tui"
)

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(arguments []string) int {
	if len(arguments) == 1 && (arguments[0] == "--version" || arguments[0] == "version") {
		fmt.Printf("hookshift %s\n", version)
		return 0
	}
	if len(arguments) > 0 && arguments[0] == "spike" {
		return runSpike(arguments[1:])
	}
	if len(arguments) > 0 && arguments[0] == "list" {
		return runList(arguments[1:])
	}
	if len(arguments) > 0 && arguments[0] == "verify" {
		return runVerify(arguments[1:])
	}
	if len(arguments) > 0 && arguments[0] == "play" {
		return runPlay(arguments[1:])
	}
	if len(arguments) > 0 && (arguments[0] == "--help" || arguments[0] == "-h" || arguments[0] == "help") {
		printHelp()
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
	}()
	if err := tui.Run(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "hookshift: %v\n", err)
		return 3
	}
	return 0
}

func runList(arguments []string) int {
	flags := flag.NewFlagSet("list", flag.ContinueOnError)
	jsonOutput := flags.Bool("json", false, "emit versioned JSON")
	if err := flags.Parse(arguments); err != nil {
		return 2
	}
	missions := []map[string]any{
		{"id": "tutorial", "version": 1, "available": true},
		{"id": "lost-response", "version": 1, "available": true},
	}
	if *jsonOutput {
		payload := map[string]any{"schema_version": "hookshift.missions.v1", "missions": missions}
		if err := json.NewEncoder(os.Stdout).Encode(payload); err != nil {
			return 3
		}
		return 0
	}
	for _, mission := range missions {
		fmt.Println(mission["id"])
	}
	return 0
}

func runVerify(arguments []string) int {
	if len(arguments) == 0 || arguments[0] != "lost-response" {
		fmt.Fprintln(os.Stderr, "usage: hookshift verify lost-response [--seed N] [--path stable-retry|fresh-event] [--json|--plain]")
		return 2
	}
	flags := flag.NewFlagSet("verify lost-response", flag.ContinueOnError)
	seed := flags.Int64("seed", 42, "deterministic scenario seed")
	path := flags.String("path", "stable-retry", "operator route")
	jsonOutput := flags.Bool("json", false, "emit versioned JSON")
	plain := flags.Bool("plain", false, "emit a plain transcript")
	stateDir := flags.String("state-dir", "", "retain run databases in this directory")
	if err := flags.Parse(arguments[1:]); err != nil {
		return 2
	}
	result, err := scenario.VerifyLostResponse(context.Background(), *seed, *path, *stateDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 3
	}
	if *jsonOutput && !*plain {
		if err := scenario.EncodeJSON(result); err != nil {
			fmt.Fprintln(os.Stderr, "hookshift:", err)
			return 3
		}
	} else {
		printDebrief(result)
	}
	if !result.Passed {
		return 1
	}
	return 0
}

func runPlay(arguments []string) int {
	if len(arguments) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hookshift play <tutorial|lost-response> [--seed N]")
		return 2
	}
	flags := flag.NewFlagSet("play", flag.ContinueOnError)
	seed := flags.Int64("seed", 42, "deterministic scenario seed")
	if err := flags.Parse(arguments[1:]); err != nil {
		return 2
	}
	if arguments[0] == "tutorial" {
		fmt.Println("HOOKSHIFT TUTORIAL\n\nSubmit an order, inspect its delivery, and confirm one shipment.\nPress Enter to dispatch the tutorial order.")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
		result, err := scenario.VerifyLostResponse(context.Background(), *seed, "stable-retry", "")
		if err != nil {
			fmt.Fprintln(os.Stderr, "hookshift:", err)
			return 3
		}
		printDebrief(result)
		return boolExit(result.Passed)
	}
	if arguments[0] != "lost-response" {
		fmt.Fprintf(os.Stderr, "unknown mission %q\n", arguments[0])
		return 2
	}
	fmt.Println("LOST RESPONSE\n\nShipping committed the shipment, but the sender saw the connection close.\nThe original delivery is waiting to retry.\n\n[r] replay the stable delivery  [f] publish a fresh event")
	choice, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	path := "stable-retry"
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(choice)), "f") {
		path = "fresh-event"
	}
	result, err := scenario.VerifyLostResponse(context.Background(), *seed, path, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 3
	}
	printDebrief(result)
	return boolExit(result.Passed)
}

func printDebrief(result scenario.Verification) {
	verdict := "PASS"
	if !result.Passed {
		verdict = "FAIL"
	}
	fmt.Printf("HOOKSHIFT DEBRIEF — %s\npath: %s\nrequests: %d  receipts: %d  shipments: %d\n", verdict, result.Path, result.Requests, result.Receipts, result.Shipments)
	for _, delivery := range result.Deliveries {
		fmt.Printf("delivery %s: %s after %d attempt(s)\n", delivery.DeliveryID, delivery.Status, delivery.Attempts)
	}
	for _, assertion := range result.Assertions {
		mark := "ok"
		if !assertion.Passed {
			mark = "!!"
		}
		fmt.Printf("[%s] %s: expected %d, observed %d\n", mark, assertion.Name, assertion.Expected, assertion.Actual)
	}
}

func boolExit(passed bool) int {
	if passed {
		return 0
	}
	return 1
}

func runSpike(arguments []string) int {
	if len(arguments) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hookshift spike <concurrent-writers|response-loss|writer>")
		return 2
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var result spike.Result
	var err error
	switch arguments[0] {
	case "concurrent-writers":
		executable, executableErr := os.Executable()
		if executableErr != nil {
			err = executableErr
			break
		}
		result, err = spike.ConcurrentWriters(ctx, executable)
	case "response-loss":
		result, err = spike.ResponseLoss(ctx)
	case "writer":
		flags := flag.NewFlagSet("spike writer", flag.ContinueOnError)
		dbPath := flags.String("db", "", "database path")
		id := flags.String("id", "", "writer identifier")
		if parseErr := flags.Parse(arguments[1:]); parseErr != nil || *dbPath == "" || *id == "" {
			return 2
		}
		if err := spike.Write(ctx, *dbPath, *id); err != nil {
			fmt.Fprintf(os.Stderr, "hookshift: %v\n", err)
			return 3
		}
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown spike check %q\n", arguments[0])
		return 2
	}
	if printErr := spike.PrintJSON(result); printErr != nil {
		fmt.Fprintf(os.Stderr, "hookshift: %v\n", printErr)
		return 3
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hookshift: %v\n", err)
		return 1
	}
	return 0
}

func printHelp() {
	fmt.Println(`hookshift - a playable webhook incident lab

Usage:
  hookshift                         open the terminal compatibility screen
  hookshift play lost-response --seed 42
  hookshift list --json
  hookshift verify lost-response --seed 42 --json
  hookshift spike concurrent-writers
  hookshift spike response-loss
  hookshift --version`)
}
