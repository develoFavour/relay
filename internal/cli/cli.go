// Package cli implements the relay command-line client. Run is pure I/O
// (arguments in, writers out) so commands are testable end to end.
package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"text/tabwriter"
	"time"
)

const usage = `relay - command-line client for the Relay API

usage:
  relay [-api URL] <command> [flags] [args]

commands:
  start  -workflow NAME [-version N] [-input JSON]   start an execution
  get    ID                                          show an execution
  list                                               list recent executions
  events ID                                          print the event history
  watch  ID                                          follow events live (SSE)
  signal ID NAME [JSON_PAYLOAD]                       send a signal
  cancel ID [REASON]                                 cancel an execution
  health                                             check the API

The API URL defaults to $RELAY_API_URL or http://localhost:8080.
Set $RELAY_API_TOKEN when the API requires authentication.
`

// Run executes one CLI invocation and returns its exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	global := flag.NewFlagSet("relay", flag.ContinueOnError)
	global.SetOutput(stderr)
	apiURL := global.String("api", defaultAPIURL(), "Relay API base URL")
	if err := global.Parse(args); err != nil {
		return 2
	}
	rest := global.Args()
	if len(rest) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}

	a := &app{
		client: &client{
			baseURL: strings.TrimRight(*apiURL, "/"),
			token:   os.Getenv("RELAY_API_TOKEN"),
			http:    &http.Client{Timeout: 30 * time.Second},
		},
		out:    stdout,
		errOut: stderr,
	}

	cmd, cmdArgs := rest[0], rest[1:]
	switch cmd {
	case "start":
		return a.start(cmdArgs)
	case "get":
		return a.get(cmdArgs)
	case "list":
		return a.list(cmdArgs)
	case "events":
		return a.events(cmdArgs)
	case "watch":
		return a.watch(cmdArgs)
	case "signal":
		return a.signal(cmdArgs)
	case "cancel":
		return a.cancel(cmdArgs)
	case "health":
		return a.health(cmdArgs)
	default:
		fmt.Fprintf(stderr, "relay: unknown command %q\n\n%s", cmd, usage)
		return 2
	}
}

func defaultAPIURL() string {
	if v := os.Getenv("RELAY_API_URL"); v != "" {
		return v
	}
	return "http://localhost:8080"
}

type app struct {
	client *client
	out    io.Writer
	errOut io.Writer
}

func (a *app) fail(op string, err error) {
	fmt.Fprintf(a.errOut, "relay %s: %v\n", op, err)
}

func (a *app) start(args []string) int {
	fs := flag.NewFlagSet("start", flag.ContinueOnError)
	fs.SetOutput(a.errOut)
	workflow := fs.String("workflow", "", "workflow name (required)")
	version := fs.Int("version", 1, "workflow version")
	input := fs.String("input", "", "workflow input as JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *workflow == "" {
		fmt.Fprintln(a.errOut, "relay start: -workflow is required")
		return 2
	}

	body := map[string]any{"workflow": *workflow, "version": *version}
	if *input != "" {
		if !json.Valid([]byte(*input)) {
			fmt.Fprintln(a.errOut, "relay start: -input must be valid JSON")
			return 2
		}
		body["input"] = json.RawMessage(*input)
	}

	data, err := a.client.do(context.Background(), http.MethodPost, "/api/v1/executions", body)
	if err != nil {
		a.fail("start", err)
		return 1
	}
	return a.printJSON(data)
}

func (a *app) get(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.errOut, "usage: relay get ID")
		return 2
	}
	data, err := a.client.do(context.Background(), http.MethodGet, "/api/v1/executions/"+args[0], nil)
	if err != nil {
		a.fail("get", err)
		return 1
	}
	return a.printJSON(data)
}

func (a *app) list(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(a.errOut, "usage: relay list")
		return 2
	}
	data, err := a.client.do(context.Background(), http.MethodGet, "/api/v1/executions", nil)
	if err != nil {
		a.fail("list", err)
		return 1
	}

	var rows []struct {
		ID        string    `json:"id"`
		Workflow  string    `json:"workflow"`
		Status    string    `json:"status"`
		CreatedAt time.Time `json:"createdAt"`
	}
	if err := json.Unmarshal(data, &rows); err != nil {
		a.fail("list", err)
		return 1
	}

	tw := tabwriter.NewWriter(a.out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tWORKFLOW\tSTATUS\tCREATED")
	for _, row := range rows {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", row.ID, row.Workflow, row.Status, row.CreatedAt.Format(time.RFC3339))
	}
	if err := tw.Flush(); err != nil {
		a.fail("list", err)
		return 1
	}
	return 0
}

func (a *app) events(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.errOut, "usage: relay events ID")
		return 2
	}
	data, err := a.client.do(context.Background(), http.MethodGet, "/api/v1/executions/"+args[0]+"/events", nil)
	if err != nil {
		a.fail("events", err)
		return 1
	}
	var events []eventRow
	if err := json.Unmarshal(data, &events); err != nil {
		a.fail("events", err)
		return 1
	}
	for _, e := range events {
		a.printEvent(e)
	}
	return 0
}

// watch follows the SSE stream until the execution is terminal.
func (a *app) watch(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(a.errOut, "usage: relay watch ID")
		return 2
	}
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
		a.client.baseURL+"/api/v1/executions/"+args[0]+"/stream", nil)
	if err != nil {
		a.fail("watch", err)
		return 1
	}
	a.client.authorize(req)
	// No client timeout: watching may wait for a human approval for a long time.
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		a.fail("watch", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		a.fail("watch", fmt.Errorf("status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw))))
		return 1
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	event := ""
	for scanner.Scan() {
		line := scanner.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data := strings.TrimPrefix(line, "data: ")
			if event == "event" {
				var e eventRow
				if err := json.Unmarshal([]byte(data), &e); err == nil {
					a.printEvent(e)
				}
			} else {
				fmt.Fprintf(a.out, "%s: %s\n", event, data)
			}
			event = ""
		}
	}
	if err := scanner.Err(); err != nil {
		a.fail("watch", err)
		return 1
	}
	return 0
}

func (a *app) signal(args []string) int {
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(a.errOut, "usage: relay signal ID NAME [JSON_PAYLOAD]")
		return 2
	}
	payload := json.RawMessage("null")
	if len(args) == 3 {
		if !json.Valid([]byte(args[2])) {
			fmt.Fprintln(a.errOut, "relay signal: payload must be valid JSON")
			return 2
		}
		payload = json.RawMessage(args[2])
	}
	data, err := a.client.do(context.Background(), http.MethodPost,
		"/api/v1/executions/"+args[0]+"/signals/"+args[1], payload)
	if err != nil {
		a.fail("signal", err)
		return 1
	}
	return a.printJSON(data)
}

func (a *app) cancel(args []string) int {
	if len(args) < 1 || len(args) > 2 {
		fmt.Fprintln(a.errOut, "usage: relay cancel ID [REASON]")
		return 2
	}
	body := map[string]string{}
	if len(args) == 2 {
		body["reason"] = args[1]
	}
	data, err := a.client.do(context.Background(), http.MethodPost,
		"/api/v1/executions/"+args[0]+"/cancel", body)
	if err != nil {
		a.fail("cancel", err)
		return 1
	}
	return a.printJSON(data)
}

func (a *app) health(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(a.errOut, "usage: relay health")
		return 2
	}
	data, err := a.client.do(context.Background(), http.MethodGet, "/api/v1/health", nil)
	if err != nil {
		a.fail("health", err)
		return 1
	}
	return a.printJSON(data)
}

// --- output ----------------------------------------------------------------

type eventRow struct {
	Seq     int64           `json:"seq"`
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload"`
}

func (a *app) printEvent(e eventRow) {
	payload := string(e.Payload)
	if payload == "" {
		payload = "{}"
	}
	fmt.Fprintf(a.out, "%-3d %-20s %s\n", e.Seq, e.Type, payload)
}

func (a *app) printJSON(raw json.RawMessage) int {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		a.fail("decode", err)
		return 1
	}
	pretty, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		a.fail("encode", err)
		return 1
	}
	fmt.Fprintln(a.out, string(pretty))
	return 0
}

// --- HTTP client -----------------------------------------------------------

type client struct {
	baseURL string
	token   string
	http    *http.Client
}

// authorize adds the machine-to-machine bearer token when one is configured.
func (c *client) authorize(req *http.Request) {
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// do performs a request and unwraps the API envelope. A non-nil body is
// marshalled as JSON (json.RawMessage passes through verbatim).
func (c *client) do(ctx context.Context, method, path string, body any) (json.RawMessage, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c.authorize(req)

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}

	var envelope struct {
		Data  json.RawMessage `json:"data"`
		Error *apiError       `json:"error"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, fmt.Errorf("decode response (status %d): %w", resp.StatusCode, err)
		}
	}
	if resp.StatusCode >= http.StatusBadRequest || envelope.Error != nil {
		if envelope.Error != nil {
			return nil, fmt.Errorf("%s: %s", envelope.Error.Code, envelope.Error.Message)
		}
		return nil, fmt.Errorf("request failed with status %d", resp.StatusCode)
	}
	return envelope.Data, nil
}
