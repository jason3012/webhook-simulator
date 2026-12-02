package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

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
  hookshift spike concurrent-writers
  hookshift spike response-loss
  hookshift --version`)
}
