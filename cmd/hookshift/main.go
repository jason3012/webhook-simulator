package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/charmbracelet/x/term"
	"github.com/jason3012/webhook-simulator/internal/crash"
	"github.com/jason3012/webhook-simulator/internal/delivery"
	"github.com/jason3012/webhook-simulator/internal/progress"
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
	if len(arguments) > 0 && arguments[0] == "__worker" {
		return runPrivateWorker(arguments[1:])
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
	if len(arguments) > 0 && arguments[0] == "sandbox" {
		return runSandbox(arguments[1:])
	}
	if len(arguments) > 0 && (arguments[0] == "--help" || arguments[0] == "-h" || arguments[0] == "help") {
		printHelp()
		return 0
	}
	if len(arguments) != 0 {
		fmt.Fprintln(os.Stderr, "Unknown command. Run hookshift --help.")
		return 2
	}
	if !term.IsTerminal(os.Stdin.Fd()) || !term.IsTerminal(os.Stdout.Fd()) || os.Getenv("TERM") == "dumb" {
		fmt.Println("Run hookshift in an interactive terminal, or use hookshift verify all --plain.")
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	_, noColor := os.LookupEnv("NO_COLOR")
	missions := append([]string{"tutorial"}, scenario.CampaignIncidents...)
	selected, err := tui.Pick(ctx, os.Stdin, os.Stdout, missions, noColor)
	interrupted := ctx.Err() != nil
	stop()
	if interrupted {
		return 0
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "hookshift: %v\n", err)
		return 3
	}
	if selected != "" {
		return runPlay([]string{selected})
	}
	return 0
}

func runPrivateWorker(arguments []string) int {
	flags := flag.NewFlagSet("__worker", flag.ContinueOnError)
	sender := flags.String("sender", "", "sender database")
	deliveryID := flags.String("delivery", "", "delivery identifier")
	checkpoint := flags.String("checkpoint", "", "checkpoint name")
	if err := flags.Parse(arguments); err != nil || *sender == "" || *deliveryID == "" || *checkpoint == "" {
		return 2
	}
	if err := crash.Child(context.Background(), *sender, *deliveryID, *checkpoint); err != nil {
		fmt.Fprintln(os.Stderr, "hookshift worker:", err)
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
	missions := []map[string]any{{"id": "tutorial", "version": 1, "available": true}}
	for _, incident := range scenario.CampaignIncidents {
		missions = append(missions, map[string]any{"id": incident, "version": 1, "available": true})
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
	if len(arguments) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hookshift verify <incident> [--seed N] [--json|--plain]")
		return 2
	}
	incident := arguments[0]
	flags := flag.NewFlagSet("verify "+incident, flag.ContinueOnError)
	seed := flags.Int64("seed", 42, "deterministic scenario seed")
	path := flags.String("path", "canonical", "operator route")
	jsonOutput := flags.Bool("json", false, "emit versioned JSON")
	plain := flags.Bool("plain", false, "emit a plain transcript")
	stateDir := flags.String("state-dir", "", "retain run databases in this directory")
	exportPath := flags.String("export", "", "write an atomic JSON result export")
	if err := flags.Parse(arguments[1:]); err != nil {
		return 2
	}
	if incident == "all" {
		results := make([]scenario.Verification, 0, len(scenario.CampaignIncidents))
		passed := true
		for _, campaignIncident := range scenario.CampaignIncidents {
			result, err := scenario.VerifyCampaign(context.Background(), campaignIncident, *seed, "canonical")
			if err != nil {
				fmt.Fprintln(os.Stderr, "hookshift:", err)
				return 3
			}
			results = append(results, result)
			passed = passed && result.Passed
		}
		report := map[string]any{"schema_version": "hookshift.campaign.v1", "passed": passed, "results": results}
		if *exportPath != "" {
			if err := writeExport(*exportPath, report); err != nil {
				fmt.Fprintln(os.Stderr, "hookshift export:", err)
				return 3
			}
		}
		if *jsonOutput && !*plain {
			encoder := json.NewEncoder(os.Stdout)
			encoder.SetIndent("", "  ")
			if err := encoder.Encode(report); err != nil {
				return 3
			}
		} else {
			for _, result := range results {
				printDebrief(result)
			}
		}
		return boolExit(passed)
	}
	var result scenario.Verification
	var err error
	if incident == "lost-response" && *stateDir != "" {
		selectedPath := *path
		if selectedPath == "canonical" {
			selectedPath = "stable-retry"
		} else if selectedPath == "losing" {
			selectedPath = "fresh-event"
		}
		result, err = scenario.VerifyLostResponse(context.Background(), *seed, selectedPath, *stateDir)
	} else {
		result, err = scenario.VerifyCampaign(context.Background(), incident, *seed, *path)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 3
	}
	if *exportPath != "" {
		if err := writeExport(*exportPath, result); err != nil {
			fmt.Fprintln(os.Stderr, "hookshift export:", err)
			return 3
		}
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
	_ = flags.Bool("ascii", false, "use ASCII-only rendering")
	noColor := flags.Bool("no-color", false, "disable color")
	_ = flags.Bool("reduced-motion", false, "disable nonessential motion")
	progressPath := flags.String("progress", "", "campaign progress file")
	if err := flags.Parse(arguments[1:]); err != nil {
		return 2
	}
	if term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) && os.Getenv("TERM") != "dumb" {
		return runDashboard(arguments[0], *seed, *progressPath, *noColor)
	}
	reader := bufio.NewReader(os.Stdin)
	ctx := context.Background()
	var result scenario.Verification
	var err error
	switch arguments[0] {
	case "tutorial":
		fmt.Println("HOOKSHIFT TUTORIAL\n\nFollow an order from the queue to Shipping.\nPress Enter to dispatch one order, or q to quit.")
		if choice, readErr := reader.ReadString('\n'); readErr != nil || strings.TrimSpace(choice) != "" {
			return 0
		}
		result, err = scenario.VerifyTutorial(ctx, *seed)
	case "lost-response":
		fmt.Println("LOST RESPONSE\n\nRecover the order without creating a duplicate shipment.")
		result, err = scenario.PlayLostResponse(ctx, *seed, func(snapshot delivery.Snapshot) (string, error) {
			fmt.Printf("\nOrder -> Sender [%s] -> Shipping [no acknowledgement]\n", snapshot.Status)
			fmt.Printf("Delivery %s, attempts %d\n", snapshot.DeliveryID, snapshot.Attempts)
			return chooseRoute(reader, "Wait for the original delivery to retry", "Publish a fresh event", "stable-retry", "fresh-event")
		})
	default:
		decision, ok := campaignChoices[arguments[0]]
		if !ok {
			fmt.Fprintln(os.Stderr, "Unknown mission. Run hookshift list.")
			return 2
		}
		fmt.Printf("%s\n\n%s\n", strings.ToUpper(strings.ReplaceAll(arguments[0], "-", " ")), decision[0])
		var path string
		path, err = chooseRoute(reader, decision[1], decision[2], "canonical", "losing")
		if err == nil {
			result, err = scenario.VerifyCampaign(ctx, arguments[0], *seed, path)
		}
	}
	if err == io.EOF {
		return 0
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 3
	}
	printDebrief(result)
	if result.Passed && *progressPath != "" {
		if err := progress.MarkComplete(*progressPath, arguments[0]); err != nil {
			fmt.Fprintln(os.Stderr, "hookshift progress:", err)
			return 3
		}
	}
	return boolExit(result.Passed)
}

func runDashboard(incident string, seed int64, progressPath string, noColor bool) int {
	_, envNoColor := os.LookupEnv("NO_COLOR")
	config := tui.BoardConfig{Title: strings.ReplaceAll(incident, "-", " "), NoColor: noColor || envNoColor}
	switch incident {
	case "tutorial":
		config.Briefing, config.Action = "Follow an order from the delivery queue to Shipping.", "Dispatch one order"
		config.Execute = func(ctx context.Context, _ bool) (scenario.Verification, error) {
			return scenario.VerifyTutorial(ctx, seed)
		}
	case "lost-response":
		config.Briefing = "Recover the order without creating a duplicate shipment."
		config.Action, config.Alternative = "Wait for the original delivery to retry", "Publish a fresh event"
		config.Observe = func(ctx context.Context, choose func(delivery.Snapshot) (string, error)) (scenario.Verification, error) {
			return scenario.PlayLostResponse(ctx, seed, choose)
		}
	default:
		decision, ok := campaignChoices[incident]
		if !ok {
			fmt.Fprintln(os.Stderr, "Unknown mission. Run hookshift list.")
			return 2
		}
		config.Briefing, config.Action, config.Alternative = decision[0], decision[1], decision[2]
		config.Execute = func(ctx context.Context, alternative bool) (scenario.Verification, error) {
			path := "canonical"
			if alternative {
				path = "losing"
			}
			return scenario.VerifyCampaign(ctx, incident, seed, path)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	result, finished, err := tui.Dashboard(ctx, os.Stdin, os.Stdout, config)
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 3
	}
	if !finished {
		return 0
	}
	if result.Passed && progressPath != "" {
		if err := progress.MarkComplete(progressPath, incident); err != nil {
			fmt.Fprintln(os.Stderr, "hookshift progress:", err)
			return 3
		}
	}
	return boolExit(result.Passed)
}

func chooseRoute(reader *bufio.Reader, first, second, firstPath, secondPath string) (string, error) {
	fmt.Printf("\n[1] %s\n[2] %s\n[q] Quit\n", first, second)
	for {
		choice, err := reader.ReadString('\n')
		if err != nil {
			return "", err
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "1", "r":
			return firstPath, nil
		case "2", "f":
			return secondPath, nil
		case "q":
			return "", io.EOF
		default:
			fmt.Println("Choose 1, 2, or q.")
		}
	}
}

var campaignChoices = map[string][3]string{
	"receiver-offline":   {"Shipping is returning HTTP 503. The carrier expects to restore service after the next failed attempt.", "Preserve another retry for restoration", "Use up the remaining retries before restoration"},
	"broken-destination": {"Shipping returned HTTP 404 for its configured route.", "Repair the route and reopen the existing delivery", "Leave the failed order terminal"},
	"worker-crash":       {"A worker disappeared after claiming a delivery.", "Advance past expiry and assign a replacement", "Leave the claim with the missing worker"},
	"stale-worker":       {"Worker A is late and its lease has expired.", "Let a new worker claim and finish the order", "Keep the original worker assigned"},
	"replay-race":        {"A delivery already exists for this order.", "Replay the existing delivery", "Replay it and submit a fresh order"},
	"rate-limit":         {"Shipping returned HTTP 429. The sender has a destination cooldown.", "Wait until the cooldown expires and retry", "Stop before the retry becomes eligible"},
	"slow-destination":   {"Shipping is holding a worker while an Inventory order is ready.", "Assign a spare worker to Inventory", "Leave Inventory waiting"},
	"partial-fanout":     {"Inventory succeeded, but Shipping still needs delivery.", "Replay only Shipping", "Leave Shipping unrepaired"},
	"poisonous-event":    {"An invalid payload was quarantined after HTTP 422.", "Submit a corrected payload and retain the audit record", "Leave the order without a correction"},
	"ordered-state":      {"Inventory rejected version 2 because version 1 is missing.", "Apply version 1, then reopen version 2", "Leave version 2 terminal"},
	"retry-storm":        {"A Shipping backlog competes with an Inventory order.", "Dispatch Inventory before draining the backlog", "Leave Inventory queued with the backlog"},
}

func runSandbox(arguments []string) int {
	flags := flag.NewFlagSet("sandbox", flag.ContinueOnError)
	seed := flags.Int64("seed", 42, "deterministic sandbox seed")
	events := flags.Int("events", 5, "number of events (1-100)")
	destinations := flags.Int("destinations", 2, "number of destinations (1-3)")
	dropResponse := flags.Bool("drop-response", false, "drop the first response for each delivery")
	jsonOutput := flags.Bool("json", false, "emit versioned JSON")
	_ = flags.Bool("ascii", false, "use ASCII-only rendering")
	_ = flags.Bool("no-color", false, "disable color")
	_ = flags.Bool("reduced-motion", false, "disable nonessential motion")
	if err := flags.Parse(arguments); err != nil {
		return 2
	}
	result, err := scenario.VerifySandbox(context.Background(), scenario.SandboxConfig{
		Seed: *seed, Events: *events, Destinations: *destinations, DropResponse: *dropResponse,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "hookshift:", err)
		return 2
	}
	if *jsonOutput {
		if err := scenario.EncodeJSON(result); err != nil {
			return 3
		}
	} else {
		printDebrief(result)
	}
	return boolExit(result.Passed)
}

func printDebrief(result scenario.Verification) {
	verdict := "PASS"
	if !result.Passed {
		verdict = "FAIL"
	}
	fmt.Printf("HOOKSHIFT DEBRIEF - %s\npath: %s\nrequests: %d  receipts: %d  shipments: %d\n", verdict, result.Path, result.Requests, result.Receipts, result.Shipments)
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

func writeExport(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(filepath.Dir(path), ".hookshift-export-")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	encoder := json.NewEncoder(temporary)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return os.Rename(temporaryPath, path)
}

func runSpike(arguments []string) int {
	if len(arguments) == 0 {
		fmt.Fprintln(os.Stderr, "usage: hookshift spike <concurrent-writers|response-loss|crash-recovery|writer>")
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
	case "crash-recovery":
		flags := flag.NewFlagSet("spike crash-recovery", flag.ContinueOnError)
		checkpoint := flags.String("checkpoint", "claim-before-send", "crash checkpoint")
		if parseErr := flags.Parse(arguments[1:]); parseErr != nil {
			return 2
		}
		executable, executableErr := os.Executable()
		if executableErr != nil {
			fmt.Fprintln(os.Stderr, "hookshift:", executableErr)
			return 3
		}
		crashResult, crashErr := crash.Run(ctx, executable, *checkpoint)
		if printErr := crash.Print(crashResult); printErr != nil {
			return 3
		}
		if crashErr != nil {
			fmt.Fprintln(os.Stderr, "hookshift:", crashErr)
			return 3
		}
		if !crashResult.Passed {
			return 1
		}
		return 0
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
  hookshift                         open the terminal mission picker
  hookshift play lost-response --seed 42
  hookshift sandbox --seed 42 --events 5 --destinations 2
  hookshift list --json
  hookshift verify lost-response --seed 42 --json
  hookshift verify all --json
  hookshift spike concurrent-writers
  hookshift spike response-loss
  hookshift --version`)
}
