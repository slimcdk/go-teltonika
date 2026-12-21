package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/slimcdk/go-teltonika/device"
	"github.com/spf13/cobra"
)

// deviceFlags hold how to reach and trust a device.
type deviceFlags struct {
	host         string
	username     string
	passwordFile string
	fingerprint  string
	tofu         bool
	insecureHTTP bool
}

func (f *deviceFlags) add(cmd *cobra.Command) {
	cmd.PersistentFlags().StringVarP(&f.host, "host", "H", "", "the device's address, such as 192.168.1.1 (required)")
	cmd.PersistentFlags().StringVar(&f.username, "username", device.DefaultUsername, "account to log in with")
	cmd.PersistentFlags().StringVar(&f.passwordFile, "password-file", "", "file holding the password (default $TELTONIKA_DEVICE_PASSWORD)")
	cmd.PersistentFlags().StringVar(&f.fingerprint, "fingerprint", "", "SHA-256 fingerprint of the device's certificate (see the fingerprint command)")
	cmd.PersistentFlags().BoolVar(&f.tofu, "trust-on-first-use", false, "accept the certificate the device presents, and print its fingerprint")
	cmd.PersistentFlags().BoolVar(&f.insecureHTTP, "insecure-http", false, "log in over HTTP without encryption, for a device with HTTPS turned off: the network can read the password")
}

func (f *deviceFlags) client(a *app) (*device.Client, error) {
	if f.host == "" {
		return nil, errors.New("--host is required")
	}
	password := os.Getenv("TELTONIKA_DEVICE_PASSWORD")
	if f.passwordFile != "" {
		b, err := os.ReadFile(f.passwordFile)
		if err != nil {
			return nil, err
		}
		password = strings.TrimRight(string(b), "\r\n")
	}
	opts := []device.Option{device.WithCredentials(f.username, password), device.WithUserAgent("go-teltonika-cli/" + cliVersion())}
	switch {
	case f.fingerprint != "":
		opts = append(opts, device.WithFingerprint(f.fingerprint))
	case f.tofu:
		opts = append(opts, device.WithTrustOnFirstUse())
	case f.insecureHTTP:
		// A device that answers over HTTP only has no certificate to pin.
	default:
		return nil, errors.New("pass --fingerprint (see: go-teltonika device fingerprint --host …) or --trust-on-first-use")
	}
	if f.insecureHTTP {
		opts = append(opts, device.WithInsecureHTTP())
	}
	return device.New(f.host, opts...)
}

// noteFingerprint prints what trust on first use pinned, to pass with --fingerprint
// next time.
func (f *deviceFlags) noteFingerprint(a *app, c *device.Client) {
	if f.tofu && f.fingerprint == "" && c.Fingerprint() != "" {
		a.note("trusted the certificate %s; pass --fingerprint %s next time", c.Fingerprint(), c.Fingerprint())
	}
}

func deviceCmd(a *app) *cobra.Command {
	var f deviceFlags
	cmd := &cobra.Command{
		Use:   "device",
		Short: "Talk to a device's own web API on the network",
		Long: `device talks to the local web API of a Teltonika device that runs RutOS, at
https://<host>/api, without RMS.

The password comes from TELTONIKA_DEVICE_PASSWORD or --password-file. The device's
certificate is self-signed: pin it with --fingerprint, which the fingerprint command
reads, or accept it once with --trust-on-first-use. The password is sent over HTTPS
only, unless --insecure-http allows a device that has HTTPS turned off.`,
		Example: `  go-teltonika device fingerprint -H 192.168.1.1
  TELTONIKA_DEVICE_PASSWORD=… go-teltonika device status -H 192.168.1.1 --fingerprint AB:CD:…
  go-teltonika device api GET /system/device/status -H 192.168.1.1 --trust-on-first-use`,
	}
	f.add(cmd)

	fingerprint := &cobra.Command{
		Use:   "fingerprint",
		Short: "Print the SHA-256 fingerprint of the device's certificate",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if f.host == "" {
				return errors.New("--host is required")
			}
			fp, err := device.FetchFingerprint(cmd.Context(), f.host)
			if err != nil {
				return err
			}
			return a.print(map[string]string{"fingerprint": fp})
		},
	}

	info := &cobra.Command{
		Use:   "info",
		Short: "Show the device's name, model and API version (no login)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			out, err := c.Info(cmd.Context())
			if err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			return a.print(out)
		},
	}

	status := &cobra.Command{
		Use:   "status",
		Short: "Show the device's serial number, MAC addresses, firmware and hardware",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			out, err := c.SystemStatus(cmd.Context())
			if err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			return a.print(out.Raw)
		},
	}

	packages := &cobra.Command{
		Use:   "packages",
		Short: "List the packages installed through the Package Manager",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			out, err := c.InstalledPackages(cmd.Context())
			if err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			return a.print(out)
		},
	}

	var install bool
	upload := &cobra.Command{
		Use:   "upload-package ARCHIVE",
		Short: "Upload a Package Manager archive, and install it with --install",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			file, err := os.Open(args[0])
			if err != nil {
				return err
			}
			defer func() { _ = file.Close() }()
			pkgs, err := c.UploadPackage(cmd.Context(), filepath.Base(args[0]), file)
			if err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			if !install {
				return a.print(pkgs)
			}
			var installed []*device.Package
			for _, p := range pkgs {
				out, err := c.InstallPackage(cmd.Context(), p.Package, true)
				if err != nil {
					return err
				}
				installed = append(installed, out)
			}
			return a.print(installed)
		},
	}
	upload.Flags().BoolVar(&install, "install", false, "install the uploaded packages")

	reboot := &cobra.Command{
		Use:   "reboot",
		Short: "Reboot the device",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			if err := c.Reboot(cmd.Context()); err != nil {
				return err
			}
			a.note("the device is rebooting")
			return nil
		},
	}

	var data string
	api := &cobra.Command{
		Use:   "api [METHOD] PATH",
		Short: "Send any request to the device's API",
		Long: `api sends a request to the device's API and prints the answer's "data". PATH is
relative to /api. Most endpoints that change something take their body wrapped as
{"data": {...}}; -d sends it exactly as given.`,
		Example: `  go-teltonika device api /system/device/status -H 192.168.1.1 --fingerprint …
  go-teltonika device api PUT /date_time/ntp/client/config/ntpclient -d '{"data":{"interval":"3600"}}' -H …`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := f.client(a)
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
			var body any
			if data != "" {
				if !json.Valid([]byte(data)) {
					return errors.New("-d is not valid JSON")
				}
				body = json.RawMessage(data)
			}
			var out json.RawMessage
			if err := c.Do(cmd.Context(), method, path, body, &out); err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			return a.print(orNull(out))
		},
	}
	api.Flags().StringVarP(&data, "data", "d", "", "JSON body, sent as given")

	rmsStatus := &cobra.Command{
		Use:   "rms",
		Short: "Show the device's connection to RMS, and why it fails if it does",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, err := f.client(a)
			if err != nil {
				return err
			}
			out, err := c.RMSStatus(cmd.Context())
			if err != nil {
				return err
			}
			f.noteFingerprint(a, c)
			return a.print(out)
		},
	}

	cmd.AddCommand(fingerprint, info, status, rmsStatus, packages, upload, reboot, api)
	return cmd
}
