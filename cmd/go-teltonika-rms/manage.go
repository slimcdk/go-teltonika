package main

import (
	"errors"
	"os"
	"strings"

	rms "github.com/slimcdk/go-teltonika-rms"
	"github.com/spf13/cobra"
)

// companyOf returns the company to act for: the flag's, or the token user's own.
func companyOf(cmd *cobra.Command, c *rms.Client, company int64) (int64, error) {
	if company != 0 {
		return company, nil
	}
	u, err := c.Users.Current(cmd.Context())
	if err != nil {
		return 0, err
	}
	if u.Company == nil || u.Company.ID == 0 {
		return 0, errors.New("the token's user has no company: pass --company")
	}
	return u.Company.ID, nil
}

func readPassword(file string) (string, error) {
	if file != "" {
		b, err := os.ReadFile(file) //nolint:gosec // the user names the password file
		if err != nil {
			return "", err
		}
		return strings.TrimRight(string(b), "\r\n"), nil
	}
	if pw := os.Getenv("TELTONIKA_DEVICE_PASSWORD"); pw != "" {
		return pw, nil
	}
	return "", errors.New("no device password: pass --password-file or set TELTONIKA_DEVICE_PASSWORD")
}

// addDeviceCommands adds "add", "tag" and "untag" to the devices command.
func addDeviceCommands(a *app, devices *cobra.Command) {
	var (
		nd           rms.NewDevice
		name         string
		passwordFile string
		w            waitFlags
	)
	add := &cobra.Command{
		Use:   "add",
		Short: "Register a device in RMS",
		Long: `add registers a device in RMS by its serial number, its LAN MAC address (routers) or
IMEI (TRB gateways), and its admin password, which RMS checks when the device connects.
The password comes from --password-file or TELTONIKA_DEVICE_PASSWORD. RMS blocks a device
for a day after repeated wrong passwords.

Tags given with --tag run their actions, such as a task group, once the device connects.`,
		Example: `  TELTONIKA_DEVICE_PASSWORD=… go-teltonika-rms devices add --serial 1100000001 --mac 00:11:22:33:44:55 --tag 7 --wait`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if nd.Serial == "" || (nd.MAC == "" && nd.IMEI == "") {
				return errors.New("--serial and --mac (or --imei) are required")
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			if nd.PasswordConfirmation, err = readPassword(passwordFile); err != nil {
				return err
			}
			if nd.CompanyID, err = companyOf(cmd, c, nd.CompanyID); err != nil {
				return err
			}
			if name != "" {
				nd.Name = &name
			}
			job, err := c.Devices.Add(cmd.Context(), &rms.DevicesAddRequest{Data: []rms.NewDevice{nd}})
			if err != nil {
				return err
			}
			return a.finish(cmd.Context(), w, job, nil)
		},
	}
	add.Flags().StringVar(&nd.Serial, "serial", "", "serial number (required)")
	add.Flags().StringVar(&nd.MAC, "mac", "", "LAN MAC address, for routers")
	add.Flags().StringVar(&nd.IMEI, "imei", "", "IMEI, for TRB gateways")
	add.Flags().StringVar(&nd.DeviceSeries, "series", "rut", "rut, trb, tcr, tap, tsw, otd, dap, swm, atrm, cap, ebg or teg")
	add.Flags().StringVar(&name, "name", "", "name in RMS (default: RMS's)")
	add.Flags().Int64SliceVar(&nd.TagID, "tag", nil, "tag IDs; repeatable")
	add.Flags().Int64Var(&nd.CompanyID, "company", 0, "company (default: the token's)")
	add.Flags().StringVar(&passwordFile, "password-file", "", "file holding the device's admin password")
	w.add(add)

	var tags []int64
	tagCmd := func(use, short string, assign bool) *cobra.Command {
		cmd := &cobra.Command{
			Use:   use + " DEVICE...",
			Short: short,
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				ids, err := parseIDs(args)
				if err != nil {
					return err
				}
				if len(tags) == 0 && assign {
					return errors.New("--tag is required")
				}
				c, err := a.client()
				if err != nil {
					return err
				}
				data := make([]rms.TagAssignment, 0, len(ids))
				for _, id := range ids {
					data = append(data, rms.TagAssignment{DeviceID: id, TagID: append([]int64{}, tags...)})
				}
				if assign {
					err = c.Devices.AssignTags(cmd.Context(), &rms.DevicesAssignTagsRequest{Data: data})
				} else {
					err = c.Devices.UnassignTags(cmd.Context(), &rms.DevicesUnassignTagsRequest{Data: data})
				}
				if err != nil {
					return err
				}
				a.note("done")
				return nil
			},
		}
		cmd.Flags().Int64SliceVar(&tags, "tag", nil, "tag IDs; repeatable")
		return cmd
	}
	devices.AddCommand(add,
		tagCmd("tag", "Give devices tags, which run the tags' actions", true),
		tagCmd("untag", "Take tags from devices (without --tag: every tag)", false))
}

func tasksCmd(a *app) *cobra.Command {
	cmd := &cobra.Command{Use: "tasks", Short: "List and run task groups"}
	cmd.AddCommand(&cobra.Command{
		Use:   "groups",
		Short: "List every task group",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := a.client()
			if err != nil {
				return err
			}
			var out []rms.TaskGroup
			for g, err := range c.DeviceTasks.ListGroupsAll(cmd.Context(), nil) {
				if err != nil {
					return err
				}
				out = append(out, g)
			}
			return a.print(out)
		},
	})
	var w waitFlags
	run := &cobra.Command{
		Use:   "run GROUP DEVICE...",
		Short: "Run a task group on devices",
		Args:  cobra.MinimumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			ids, err := parseIDs(args)
			if err != nil {
				return err
			}
			c, err := a.client()
			if err != nil {
				return err
			}
			job, err := c.DeviceTasks.ExecuteGroup(cmd.Context(), ids[0], &rms.DeviceTasksExecuteGroupRequest{DeviceID: ids[1:]})
			if err != nil {
				return err
			}
			return a.finish(cmd.Context(), w, job, ids[1:])
		},
	}
	w.add(run)
	cmd.AddCommand(run)
	return cmd
}
