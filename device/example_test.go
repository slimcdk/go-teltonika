package device_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/slimcdk/go-teltonika/device"
)

func Example() {
	ctx := context.Background()

	// Read the certificate's fingerprint once, compare it with the one the web interface
	// shows, and keep it.
	fp, err := device.FetchFingerprint(ctx, "192.168.1.1")
	if err != nil {
		log.Fatal(err)
	}

	dev, err := device.New("192.168.1.1",
		device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")),
		device.WithFingerprint(fp),
	)
	if err != nil {
		log.Fatal(err)
	}
	status, err := dev.SystemStatus(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(status.Manufacturing.Serial, status.Static.FirmwareVersion, status.HasCapability("mobile"))
}

func ExampleClient_SetConfig() {
	dev, err := device.New("192.168.1.1", device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")), device.WithTrustOnFirstUse())
	if err != nil {
		log.Fatal(err)
	}
	// Any configuration section: here the NTP client's interval, in seconds.
	err = dev.SetConfig(context.Background(), "date_time/ntp/client", device.NTPClientID, map[string]string{"interval": "3600"}, nil)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("trusted", dev.Fingerprint())
}

func ExampleWithTrustOnFirstUse() {
	ctx := context.Background()
	// On a cable to a new device: trust the certificate it presents now, and keep its
	// fingerprint to pin with WithFingerprint from then on.
	dev, err := device.New("192.168.1.1",
		device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")),
		device.WithTrustOnFirstUse(),
	)
	if err != nil {
		log.Fatal(err)
	}
	info, err := dev.Info(ctx) // answers without a login
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(info.DeviceName, "API", info.APIVersion, "fingerprint", dev.Fingerprint())
}

func ExampleClient_ChangePasswordFirstLogin() {
	// A device fresh from the factory, or after ResetFactory, accepts its default
	// password only to set a new one.
	dev, err := device.New("192.168.1.1",
		device.WithPassword(os.Getenv("TELTONIKA_DEVICE_FACTORY_PASSWORD")),
		device.WithTrustOnFirstUse(),
	)
	if err != nil {
		log.Fatal(err)
	}
	if err := dev.ChangePasswordFirstLogin(context.Background(), os.Getenv("TELTONIKA_DEVICE_PASSWORD")); err != nil {
		log.Fatal(err)
	}
	fmt.Println("password set")
}

func ExampleClient_UploadPackage() {
	dev, err := device.New("192.168.1.1",
		device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")),
		device.WithFingerprint(os.Getenv("TELTONIKA_DEVICE_FINGERPRINT")),
	)
	if err != nil {
		log.Fatal(err)
	}
	if err := install(context.Background(), dev, "tool.tar.gz"); err != nil {
		log.Fatal(err)
	}
}

// install uploads a Package Manager archive, which names the device's exact firmware
// version, and installs the packages in it.
func install(ctx context.Context, dev *device.Client, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	uploaded, err := dev.UploadPackage(ctx, "tool.tar.gz", f)
	if err != nil {
		return err
	}
	for _, p := range uploaded {
		if p.Code != 0 {
			return fmt.Errorf("upload of %s failed with code %d", p.Package, p.Code)
		}
		pkg, err := dev.InstallPackage(ctx, p.Package, true)
		if err != nil {
			return err
		}
		fmt.Println(pkg.Package, pkg.InstalledVersion, pkg.Status)
	}
	return nil
}

func ExampleClient_Modems() {
	dev, err := device.New("192.168.1.1",
		device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")),
		device.WithFingerprint(os.Getenv("TELTONIKA_DEVICE_FINGERPRINT")),
	)
	if err != nil {
		log.Fatal(err)
	}
	modems, err := dev.Modems(context.Background())
	switch {
	case errors.Is(err, device.ErrNotFound):
		fmt.Println("no modem")
	case err != nil:
		log.Fatal(err)
	}
	for _, m := range modems {
		fmt.Println(m.ID, m.Model, m.Operator, m.PINState)
	}
}

// Code that uses the client can be tested against a fake device. It needs HTTPS, and a
// login.
func Example_testServer() {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/login":
			_, _ = io.WriteString(w, `{"success":true,"data":{"token":"t","expires":299}}`)
		case "/api/firmware/device/status":
			_, _ = io.WriteString(w, `{"success":true,"data":{"version":"RUTE_R_00.07.24.12"}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	sum := sha256.Sum256(srv.Certificate().Raw)
	dev, err := device.New(srv.URL, device.WithPassword("pw"), device.WithFingerprint(hex.EncodeToString(sum[:])))
	if err != nil {
		fmt.Println(err)
		return
	}

	fw, err := dev.Firmware(context.Background())
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(fw.Version)
	// Output: RUTE_R_00.07.24.12
}
