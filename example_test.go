package rms_test

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"time"

	rms "github.com/slimcdk/go-teltonika-rms"
)

func Example() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	ctx := context.Background()

	for d, err := range client.Devices.ListAll(ctx, &rms.DevicesListParams{Status: "online"}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(d.ID, d.Model, d.Serial, d.Firmware)
	}
}

func ExampleJob_Wait() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	if err := uptime(client, 1234567); err != nil {
		log.Fatal(err)
	}
}

// uptime runs the uptime command on a device and prints its output.
func uptime(client *rms.Client, deviceID int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	job, err := client.Devices.ExecuteCommand(ctx, deviceID, &rms.DevicesExecuteCommandRequest{Command: "uptime"})
	if err != nil {
		return err
	}
	report, err := job.Wait(ctx, &rms.WaitOptions{Devices: []int64{deviceID}})
	if err != nil {
		return err
	}
	if err := report.Err(); err != nil {
		return err
	}
	last, _ := report.Last(deviceID)
	fmt.Println(last.Value)
	return nil
}

func ExampleError() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	_, err := client.Devices.Get(context.Background(), 1, nil)
	var e *rms.Error
	switch {
	case err == nil:
		fmt.Println("found")
	case errors.Is(err, rms.ErrNotFound):
		fmt.Println("no such device")
	case errors.As(err, &e) && errors.Is(err, rms.ErrRateLimited) && e.RateLimit != nil:
		fmt.Println("quota used up until", e.RateLimit.Reset)
	case errors.As(err, &e):
		fmt.Println(e.StatusCode, e.Errors)
	default:
		fmt.Println(err) // the request did not reach RMS
	}
}

func ExampleClient_Do() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	var out []map[string]any
	meta, err := client.Do(context.Background(), "GET", "/devices", nil, nil, &out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(meta.Total, len(out))
}

func ExampleFormatTime() {
	fmt.Println(rms.FormatTime(time.Date(2026, 12, 20, 22, 0, 0, 0, time.FixedZone("CET", 3600))))
	// Output: 2026-12-20 21:00:00
}

func ExampleDevicesService_RunCommand() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	out, err := client.Devices.RunCommand(ctx, 1234567, "uptime")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(out)
}
