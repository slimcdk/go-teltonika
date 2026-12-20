package device_test

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/slimcdk/go-teltonika-rms/device"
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
