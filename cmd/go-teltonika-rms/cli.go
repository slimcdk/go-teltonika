package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	rms "github.com/slimcdk/go-teltonika-rms"
	"github.com/spf13/cobra"
)

// version is set at link time by the release build:
//
//	-X main.version=v{{ .Version }}
var version string

func cliVersion() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

// app holds what the commands share.
type app struct {
	token   string
	baseURL string
	compact bool
	stdout  io.Writer
	stderr  io.Writer
}

func (a *app) client() (*rms.Client, error) {
	token := a.token
	if token == "" {
		token = os.Getenv("TELTONIKA_RMS_TOKEN")
	}
	if token == "" {
		return nil, errors.New("no token: pass --token or set TELTONIKA_RMS_TOKEN")
	}
	var opts []rms.Option
	if a.baseURL != "" {
		opts = append(opts, rms.WithBaseURL(a.baseURL))
	}
	opts = append(opts, rms.WithUserAgent("go-teltonika-rms-cli/"+cliVersion()))
	return rms.New(token, opts...), nil
}

// print writes v as JSON. Answer types are written as RMS sent them, from their Raw
// field, so fields the API's document does not list are kept.
func (a *app) print(v any) error {
	enc := json.NewEncoder(a.stdout)
	if !a.compact {
		enc.SetIndent("", "  ")
	}
	return enc.Encode(raw(v))
}

// raw replaces values that carry their answer's JSON in a Raw field by that JSON.
func raw(v any) any {
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return v
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		if f := rv.FieldByName("Raw"); f.IsValid() && f.Type() == reflect.TypeFor[json.RawMessage]() && f.Len() > 0 {
			return json.RawMessage(f.Bytes())
		}
	case reflect.Slice:
		if rv.Type() == reflect.TypeFor[json.RawMessage]() {
			return v
		}
		out := make([]any, rv.Len())
		for i := range out {
			out[i] = raw(rv.Index(i).Interface())
		}
		return out
	}
	return v
}

func (a *app) note(format string, args ...any) {
	_, _ = fmt.Fprintf(a.stderr, format+"\n", args...)
}

func run(args []string, stdout, stderr io.Writer) int {
	a := &app{stdout: stdout, stderr: stderr}
	root := newRoot(a)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := root.ExecuteContext(ctx); err != nil {
		_, _ = fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}

func newRoot(a *app) *cobra.Command {
	root := &cobra.Command{
		Use:   "go-teltonika-rms",
		Short: "Call the Teltonika RMS API",
		Long: `go-teltonika-rms calls the RMS API, the cloud API of Teltonika's Remote Management
System, with the github.com/slimcdk/go-teltonika-rms client.

Authentication
  Create a personal access token in RMS under Account settings → API access, and pass
  it with --token or in TELTONIKA_RMS_TOKEN.

Output
  Results go to stdout as JSON, as RMS sent them. Messages and errors go to stderr, and a
  failed command exits with status 1.

Background jobs
  Commands, reboots and other actions run in the background in RMS. Their commands print
  the job's status channel, or wait for the outcome with --wait. "job wait" follows a
  channel later; RMS keeps it for 20 minutes.

Anything else
  "api" sends any request: go-teltonika-rms api GET /devices -q status=online

A device on the network
  "device" talks to a router's own web API directly, without RMS: see
  go-teltonika-rms device --help.`,
		Example: `  go-teltonika-rms whoami
  go-teltonika-rms devices list --all
  go-teltonika-rms devices get 1234567
  go-teltonika-rms devices command 1234567 uptime --wait
  go-teltonika-rms api POST /tags -d '{"name":"field","company_id":1,"description":"In the field"}'`,
		Version:       cliVersion(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.PersistentFlags().StringVar(&a.token, "token", "", "personal access token (default $TELTONIKA_RMS_TOKEN)")
	root.PersistentFlags().StringVar(&a.baseURL, "base-url", "", "base URL of the API (default "+rms.DefaultBaseURL+")")
	root.PersistentFlags().BoolVar(&a.compact, "compact", false, "write JSON on one line")
	root.AddCommand(apiCmd(a), whoamiCmd(a), devicesCmd(a), jobCmd(a), tagsCmd(a), companiesCmd(a), creditsCmd(a), filesCmd(a), tasksCmd(a), deviceCmd(a))
	return root
}

// waitFlags adds --wait and --timeout to a command that starts a job.
type waitFlags struct {
	wait    bool
	timeout time.Duration
}

func (w *waitFlags) add(cmd *cobra.Command) {
	cmd.Flags().BoolVar(&w.wait, "wait", false, "wait for the outcome and print it")
	cmd.Flags().DurationVar(&w.timeout, "timeout", 5*time.Minute, "how long --wait waits")
}

// finish prints a job's channel, or with --wait its outcome. A failed device makes the
// command fail.
func (a *app) finish(ctx context.Context, w waitFlags, job *rms.Job, devices []int64) error {
	if !w.wait {
		a.note("job started; follow it with: go-teltonika-rms job wait %s", job.Channel)
		return a.print(map[string]string{"channel": job.Channel})
	}
	ctx, cancel := context.WithTimeout(ctx, w.timeout)
	defer cancel()
	rep, err := job.Wait(ctx, &rms.WaitOptions{Devices: devices})
	if err != nil {
		if rep != nil {
			_ = a.print(rep)
		}
		return err
	}
	if err := a.print(rep); err != nil {
		return err
	}
	return rep.Err()
}

func parseIDs(args []string) ([]int64, error) {
	ids := make([]int64, 0, len(args))
	for _, s := range args {
		id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a device ID", s)
		}
		ids = append(ids, id)
	}
	return ids, nil
}
