//go:build live

// The live test reads a real device on the network:
//
//	TELTONIKA_DEVICE_HOST=192.168.1.1 TELTONIKA_DEVICE_PASSWORD=... \
//	TELTONIKA_DEVICE_FINGERPRINT=AB:CD:... go test -tags live -run Live ./device/
//
// It only reads.
package device_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/slimcdk/go-teltonika-rms/device"
)

func TestLiveReadOnly(t *testing.T) {
	host := os.Getenv("TELTONIKA_DEVICE_HOST")
	if host == "" {
		t.Skip("TELTONIKA_DEVICE_HOST is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	fp := os.Getenv("TELTONIKA_DEVICE_FINGERPRINT")
	if fp == "" {
		var err error
		if fp, err = device.FetchFingerprint(ctx, host); err != nil {
			t.Fatal(err)
		}
		t.Logf("fingerprint (not checked): %s", fp)
	}
	dev, err := device.New(host, device.WithPassword(os.Getenv("TELTONIKA_DEVICE_PASSWORD")), device.WithFingerprint(fp))
	if err != nil {
		t.Fatal(err)
	}
	info, err := dev.Info(ctx)
	if err != nil {
		t.Fatal(err)
	}
	st, err := dev.SystemStatus(ctx)
	if err != nil {
		t.Fatal(err)
	}
	fw, err := dev.Firmware(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s %s, firmware %s, API %s", info.DeviceModel, st.Manufacturing.Serial, fw.Version, info.APIVersion)
	if _, err := dev.InstalledPackages(ctx); err != nil {
		t.Error(err)
	}
	if _, err := dev.NTPClient(ctx); err != nil {
		t.Error(err)
	}
	if st.HasCapability("mobile") {
		if _, err := dev.Modems(ctx); err != nil {
			t.Error(err)
		}
	} else if _, err := dev.Modems(ctx); !errors.Is(err, device.ErrNotFound) {
		t.Errorf("Modems on a device without a modem: %v", err)
	}
	if _, err := dev.CANGateways(ctx); err != nil && !errors.Is(err, device.ErrNotFound) {
		t.Error(err)
	}
	if err := dev.Logout(ctx); err != nil {
		t.Error(err)
	}
}
