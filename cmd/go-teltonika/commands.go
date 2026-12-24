package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/slimcdk/go-teltonika/rms"
	"github.com/spf13/cobra"
)

func apiCmd(a *app) *cobra.Command {
	var (
		query []string
		data  string
		meta  bool
	)
	cmd := &cobra.Command{
		Use:     "api [METHOD] PATH",
		GroupID: groupAnything,
		Short:   "Send any request to the RMS API",
		Long: `api sends a JSON request to any endpoint of the RMS API and prints the answer's "data".
Use it for what has no command of its own. It cannot upload or download files.

METHOD defaults to GET, or to POST when -d is given. PATH is relative to the API's base
URL, such as /devices/1234567. -d takes a JSON body, or @file to read one. A list has 10
entries unless a limit is given, and --meta shows how many there are in all. A request that
starts a background job prints the job's channel on stderr.

Teltonika lists the endpoints at https://developers.rms.teltonika-networks.com/pages/api.html.`,
		Example: `  go-teltonika api /devices -q status=online -q limit=100
  go-teltonika api PUT /devices/1234567 -d '{"name":"Router 7"}'
  go-teltonika api POST /devices/1234567/command -d '{"command":"uptime"}'`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			method, path := http.MethodGet, args[len(args)-1]
			if data != "" {
				method = http.MethodPost
			}
			if len(args) == 2 {
				method = strings.ToUpper(args[0])
			}
			q := url.Values{}
			for _, kv := range query {
				k, v, ok := strings.Cut(kv, "=")
				if !ok {
					return fmt.Errorf("-q %q: want key=value", kv)
				}
				q.Add(k, v)
			}
			var body any
			if data != "" {
				b := []byte(data)
				if name, ok := strings.CutPrefix(data, "@"); ok {
					if b, err = os.ReadFile(name); err != nil { //nolint:gosec // the user names the file to send
						return err
					}
				}
				if !json.Valid(b) {
					return errors.New("-d is not valid JSON")
				}
				body = json.RawMessage(b)
			}
			var out json.RawMessage
			m, err := c.Do(cmd.Context(), method, path, q, body, &out)
			if err != nil {
				return err
			}
			if m.Channel != "" {
				a.note("job started; follow it with: go-teltonika job wait %s", m.Channel)
			}
			if meta {
				return a.print(map[string]json.RawMessage{"data": orNull(out), "meta": orNull(m.Raw)})
			}
			return a.print(orNull(out))
		},
	}
	cmd.Flags().StringArrayVarP(&query, "query", "q", nil, "a query parameter as `KEY=VALUE`; repeatable")
	cmd.Flags().StringVarP(&data, "data", "d", "", "the body as `JSON`, or @file to read it from")
	cmd.Flags().BoolVar(&meta, "meta", false, `print {"data", "meta"} instead of the data alone`)
	return cmd
}

func orNull(b json.RawMessage) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return b
}

func whoamiCmd(a *app) *cobra.Command {
	return &cobra.Command{
		Use:     "whoami",
		GroupID: groupAccount,
		Short:   "Show the user the token belongs to",
		Long:    "whoami shows the user the token belongs to: the quickest way to see that a token works.",
		Example: "  go-teltonika whoami",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			u, err := c.Users.Current(cmd.Context())
			if err != nil {
				return err
			}
			return a.print(u)
		},
	}
}

func devicesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "devices", GroupID: groupDevices, Short: "List, inspect and act on devices"}

	var (
		p   rms.DevicesListParams
		all bool
	)
	list := &cobra.Command{
		Use:   "list",
		Short: "List devices",
		Long: `list shows the devices in RMS: 10 of them, unless --limit or --all says otherwise. When
there are more, a message says how many. The filters narrow the list down, and can be
combined.`,
		Example: `  go-teltonika devices list --all
  go-teltonika devices list --status offline --all
  go-teltonika devices list --model RUT204 --tag 7
  go-teltonika devices list --search 1100000001`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			if !all {
				page, err := c.Devices.List(cmd.Context(), &p)
				if err != nil {
					return err
				}
				if page.HasMore() {
					a.note("showing %d of %d devices; --all lists every one", len(page.Items), page.Total)
				}
				return a.print(page.Items)
			}
			var out []rms.Device
			for d, err := range c.Devices.ListAll(cmd.Context(), &p) {
				if err != nil {
					return err
				}
				out = append(out, d)
			}
			return a.print(out)
		},
	}
	list.Flags().StringVar(&p.Status, "status", "", "only devices with this `status`: online, offline or not_activated")
	list.Flags().StringVar(&p.Model, "model", "", "only devices of this `model`, such as RUT204")
	list.Flags().Int64Var(&p.TagID, "tag", 0, "only devices with the tag that has this `ID`")
	list.Flags().Int64Var(&p.CompanyID, "company", 0, "only devices of the company that has this `ID`")
	list.Flags().StringVar(&p.Q, "search", "", "only devices that match this `text`")
	list.Flags().Int64Var(&p.Limit, "limit", 0, "the `number` of devices to show (default: 10, which is RMS's)")
	list.Flags().Int64Var(&p.Offset, "offset", 0, "the `number` of devices to skip")
	list.Flags().BoolVar(&all, "all", false, "show every device, however many there are")

	get := &cobra.Command{
		Use:     "get ID",
		Short:   "Show a device",
		Long:    "get shows everything that RMS tells about one device. ID is the one in RMS, which\n\"devices list\" shows.",
		Example: "  go-teltonika devices get 1234567",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := parseIDs(args)
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			d, err := c.Devices.Get(cmd.Context(), ids[0], nil)
			if err != nil {
				return err
			}
			return a.print(d)
		},
	}

	var cw waitFlags
	command := &cobra.Command{
		Use:   "command ID COMMAND...",
		Short: "Run a shell command on a device",
		Long: `command runs a shell command on the device through RMS. The device must be connected
to RMS. Put a command that has options of its own after --. Its words are then joined by
spaces, so quote it as a whole when it has quotes, a | or a ; of its own.

With --wait the output is in "value" of the device's last message. RMS sees the command and
its output, so leave passwords out of both.`,
		Example: `  go-teltonika devices command 1234567 uptime --wait
  go-teltonika devices command 1234567 --wait -- df -h /overlay
  go-teltonika devices command 1234567 --wait 'logread | grep "my program"'`,
		Args: cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := parseIDs(args[:1])
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			job, err := c.Devices.ExecuteCommand(cmd.Context(), ids[0], &rms.DevicesExecuteCommandRequest{Command: strings.Join(args[1:], " ")})
			if err != nil {
				return err
			}
			return a.finish(cmd.Context(), cw, job, ids)
		},
	}
	cw.add(command)

	var rw waitFlags
	reboot := &cobra.Command{
		Use:   "reboot ID...",
		Short: "Reboot devices",
		Long: `reboot restarts one or more devices through RMS. They must be connected to it. With --wait
it waits for the outcome on every device, and fails if one of them failed.`,
		Example: `  go-teltonika devices reboot 1234567 --wait
  go-teltonika devices reboot 1234567 2345678`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := parseIDs(args)
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			job, err := c.Devices.ExecuteAction(cmd.Context(), &rms.DevicesExecuteActionRequest{Action: rms.DevicesExecuteActionRequestActionReboot, DeviceID: ids})
			if err != nil {
				return err
			}
			return a.finish(cmd.Context(), rw, job, ids)
		},
	}
	rw.add(reboot)

	cmd.AddCommand(list, get, command, reboot)
	addDeviceCommands(a, cmd)
	return cmd
}

func jobCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "job", GroupID: groupDevices, Short: "Follow a background job by its status channel"}
	status := &cobra.Command{
		Use:   "status CHANNEL",
		Short: "Show a job's messages so far",
		Long: `status shows what a job has reported until now, device by device, and does not wait.
CHANNEL is what the command that started the job printed. RMS keeps it for 20 minutes. It
fails with 404 until the first message has come, and once the channel is gone.`,
		Example: "  go-teltonika job status private-0123456789",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			rep, err := c.Job(args[0]).Status(cmd.Context())
			if err != nil {
				return err
			}
			return a.print(rep)
		},
	}
	var w waitFlags
	var devices []string
	wait := &cobra.Command{
		Use:   "wait CHANNEL",
		Short: "Wait until a job has ended on every device, and show its messages",
		Long: `wait follows a job until it has ended on every device, prints its messages and fails if
a device failed. RMS reports on a device when its action starts, so name the devices with
--device when there are several, or one that starts late is left out. It waits two minutes at
most for the first message.`,
		Example: `  go-teltonika job wait private-0123456789
  go-teltonika job wait private-0123456789 --device 1234567,2345678 --timeout 10m`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := parseIDs(devices)
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			w.wait = true
			return a.finish(cmd.Context(), w, c.Job(args[0]), ids)
		},
	}
	w.add(wait)
	_ = wait.Flags().MarkHidden("wait")
	wait.Flags().Lookup("timeout").Usage = "the longest `time` to wait, such as 30s or 10m"
	wait.Flags().StringSliceVar(&devices, "device", nil, "`ID`s of the devices to wait for (default: every device the job reports on)")
	cmd.AddCommand(status, wait)
	return cmd
}

func tagsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "tags", GroupID: groupDevices, Short: "List tags"}
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Short:   "List every tag",
		Long:    "list shows every tag, with the ID for --tag in other commands.",
		Example: "  go-teltonika tags list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			var out []rms.Tag
			for t, err := range c.Tags.ListAll(cmd.Context(), nil) {
				if err != nil {
					return err
				}
				out = append(out, t)
			}
			return a.print(out)
		},
	})
	return cmd
}

func companiesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "companies", GroupID: groupAccount, Short: "List companies"}
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Short:   "List every company the token can see",
		Long:    "list shows every company the token can see, with the ID for --company in other commands.",
		Example: "  go-teltonika companies list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			var out []rms.Company
			for co, err := range c.Companies.ListAll(cmd.Context(), nil) {
				if err != nil {
					return err
				}
				out = append(out, co)
			}
			return a.print(out)
		},
	})
	return cmd
}

func creditsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "credits", GroupID: groupAccount, Short: "Show credits"}
	cmd.AddCommand(&cobra.Command{
		Use:     "summary",
		Short:   "Show the company's credits and monitored devices",
		Long:    "summary shows the company's credits, its monitored devices and how long the credits last.",
		Example: "  go-teltonika credits summary",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			s, err := c.Credits.Summary(cmd.Context(), nil)
			if err != nil {
				return err
			}
			return a.print(s)
		},
	})
	return cmd
}

func filesCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "files", GroupID: groupDevices, Short: "List, upload and download files in RMS"}
	cmd.AddCommand(&cobra.Command{
		Use:     "list",
		Short:   "List every file",
		Long:    "list shows every file that is stored in RMS, with the ID for \"files download\".",
		Example: "  go-teltonika files list",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			var out []rms.File
			for f, err := range c.Files.ListAll(cmd.Context(), nil) {
				if err != nil {
					return err
				}
				out = append(out, f)
			}
			return a.print(out)
		},
	})

	var up rms.FileUpload
	upload := &cobra.Command{
		Use:   "upload PATH",
		Short: "Upload a file, and print its ID",
		Long: `upload stores a file in RMS. --type says what it is: a configuration backup
(config), a firmware image (firmware), or a file for task groups to put on devices
(device_task_manager_file).`,
		Example: `  go-teltonika files upload package.ipk --description "Version 1.4"
  go-teltonika files upload backup.tar.gz --type config`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			f, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer func() { _ = f.Close() }()
			up.File, up.FileName = f, filepath.Base(args[0])
			id, err := c.Files.Upload(cmd.Context(), &up)
			if err != nil {
				return err
			}
			return a.print(map[string]int64{"id": id})
		},
	}
	upload.Flags().StringVar(&up.Type, "type", rms.FileUploadTypeDeviceTaskManagerFile, "the `type` of file: config, firmware or device_task_manager_file")
	upload.Flags().StringVar(&up.Description, "description", "", "a `text` to show beside it in RMS")
	upload.Flags().Int64Var(&up.CompanyID, "company", 0, "`ID` of the company to store it for (default: the token's)")

	var output string
	download := &cobra.Command{
		Use:   "download ID",
		Short: "Download a file",
		Long: `download writes a file from RMS to the current folder, under the name it has there. A
file that has this name already is overwritten. -o chooses another name, or - for stdout.`,
		Example: `  go-teltonika files download 4711
  go-teltonika files download 4711 -o backup.tar.gz`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			d, err := c.Files.Download(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			name := output
			if name == "" && d.FileName != "" {
				name = filepath.Base(d.FileName) // which chooses no other folder
			}
			if name == "" || name == "-" {
				_, err := a.stdout.Write(d.Data)
				return err
			}
			if err := os.WriteFile(name, d.Data, 0o600); err != nil {
				return err
			}
			a.note("wrote %s (%d bytes)", name, len(d.Data))
			return nil
		},
	}
	download.Flags().StringVarP(&output, "output", "o", "", "the `file` to write, or - for stdout (default: its name in RMS)")

	cmd.AddCommand(upload, download)
	return cmd
}
