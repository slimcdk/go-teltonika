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

	rms "github.com/slimcdk/go-teltonika-rms"
	"github.com/spf13/cobra"
)

func apiCmd(a *app) *cobra.Command {
	var (
		query []string
		data  string
		meta  bool
	)
	cmd := &cobra.Command{
		Use:   "api [METHOD] PATH",
		Short: "Send any request to the RMS API",
		Long: `api sends a request to any endpoint of the RMS API and prints the answer's "data".

METHOD defaults to GET, or to POST when -d is given. PATH is relative to the API's base
URL, such as /devices/1234567. -d takes a JSON body, or @file to read one.`,
		Example: `  go-teltonika-rms api /devices -q status=online -q limit=100
  go-teltonika-rms api PUT /devices/1234567 -d '{"name":"Boat 7"}'
  go-teltonika-rms api POST /devices/1234567/command -d '{"command":"uptime"}'`,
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
				a.note("job started; follow it with: go-teltonika-rms job wait %s", m.Channel)
			}
			if meta {
				return a.print(map[string]json.RawMessage{"data": orNull(out), "meta": orNull(m.Raw)})
			}
			return a.print(orNull(out))
		},
	}
	cmd.Flags().StringArrayVarP(&query, "query", "q", nil, "query parameter as key=value; repeatable")
	cmd.Flags().StringVarP(&data, "data", "d", "", "JSON body, or @file")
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
		Use:   "whoami",
		Short: "Show the user the token belongs to",
		Args:  cobra.NoArgs,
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
	cmd := &cobra.Command{Use: "devices", Short: "List, inspect and act on devices"}

	var (
		p   rms.DevicesListParams
		all bool
	)
	list := &cobra.Command{
		Use:   "list",
		Short: "List devices",
		Args:  cobra.NoArgs,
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
	list.Flags().StringVar(&p.Status, "status", "", "online, offline or not_activated")
	list.Flags().StringVar(&p.Model, "model", "", "device model, such as RUT204")
	list.Flags().Int64Var(&p.TagID, "tag", 0, "tag ID")
	list.Flags().Int64Var(&p.CompanyID, "company", 0, "company ID")
	list.Flags().StringVar(&p.Q, "search", "", "free-text search")
	list.Flags().Int64Var(&p.Limit, "limit", 0, "page size (RMS's default is 10)")
	list.Flags().Int64Var(&p.Offset, "offset", 0, "skip this many devices")
	list.Flags().BoolVar(&all, "all", false, "list every page")

	get := &cobra.Command{
		Use:   "get ID",
		Short: "Show a device",
		Args:  cobra.ExactArgs(1),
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
to RMS. Put a command that has options of its own after --, or quote it.`,
		Example: `  go-teltonika-rms devices command 1234567 uptime --wait
  go-teltonika-rms devices command 1234567 --wait -- df -h /overlay`,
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
		Args:  cobra.MinimumNArgs(1),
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
	cmd := &cobra.Command{Use: "job", Short: "Follow a background job by its status channel"}
	status := &cobra.Command{
		Use:   "status CHANNEL",
		Short: "Show a job's messages so far",
		Args:  cobra.ExactArgs(1),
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
		Args:  cobra.ExactArgs(1),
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
	wait.Flags().StringSliceVar(&devices, "device", nil, "device IDs to wait for (default: every device the job reports on)")
	cmd.AddCommand(status, wait)
	return cmd
}

func tagsCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "tags", Short: "List tags"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List every tag",
		Args:  cobra.NoArgs,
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
	cmd := &cobra.Command{Use: "companies", Short: "List companies"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List every company the token can see",
		Args:  cobra.NoArgs,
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
	cmd := &cobra.Command{Use: "credits", Short: "Show credits"}
	cmd.AddCommand(&cobra.Command{
		Use:   "summary",
		Short: "Show the company's credits and monitored devices",
		Args:  cobra.NoArgs,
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
	cmd := &cobra.Command{Use: "files", Short: "List, upload and download files in RMS"}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List every file",
		Args:  cobra.NoArgs,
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
	upload.Flags().StringVar(&up.Type, "type", rms.FileUploadTypeDeviceTaskManagerFile, "config, firmware or device_task_manager_file")
	upload.Flags().StringVar(&up.Description, "description", "", "description shown in RMS")
	upload.Flags().Int64Var(&up.CompanyID, "company", 0, "company to store it for (default: the token's)")

	var output string
	download := &cobra.Command{
		Use:   "download ID",
		Short: "Download a file",
		Args:  cobra.ExactArgs(1),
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
			if name == "" {
				name = d.FileName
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
	download.Flags().StringVarP(&output, "output", "o", "", "file to write (default: RMS's name for it; - for stdout)")

	cmd.AddCommand(upload, download)
	return cmd
}
