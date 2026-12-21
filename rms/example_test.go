package rms_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"github.com/slimcdk/go-teltonika/rms"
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

func ExampleNew() {
	// The defaults retry twice; a nightly job can afford to wait longer for RMS.
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"),
		rms.WithRetryPolicy(rms.RetryPolicy{MaxRetries: 5, MinWait: 2 * time.Second, MaxWait: time.Minute}),
		rms.WithLogger(slog.New(slog.NewTextHandler(os.Stderr, nil))), // requests, without secrets
		rms.WithUserAgent("inventory-sync/1.0"),
	)
	page, err := client.Devices.List(context.Background(), &rms.DevicesListParams{Limit: 50})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(len(page.Items), "of", page.Total, "devices; more:", page.HasMore())
}

func ExampleWithTokenFunc() {
	// With OAuth 2.0, the client asks for the current access token before each request.
	// With golang.org/x/oauth2 the function is:
	//
	//	tok, err := tokenSource.Token()
	//	if err != nil {
	//		return "", err
	//	}
	//	return tok.AccessToken, nil
	client := rms.New("", rms.WithTokenFunc(func(ctx context.Context) (string, error) {
		return os.Getenv("RMS_ACCESS_TOKEN"), nil
	}))
	me, err := client.Users.Current(context.Background())
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(me.Email)
}

func ExampleWithResponse() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	var resp rms.Response
	if _, err := client.Devices.List(context.Background(), nil, rms.WithResponse(&resp)); err != nil {
		log.Fatal(err)
	}
	fmt.Println("HTTP", resp.StatusCode, "after", resp.Attempts, "attempts")
	if rl, ok := client.RateLimit(); ok {
		fmt.Println(rl.Remaining, "of", rl.Limit, "requests left until", rl.Reset)
	}
}

func ExampleFilesService_Upload() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	if err := uploadPackage(client, "tool_1.2.0_mipsel_24kc.ipk"); err != nil {
		log.Fatal(err)
	}
}

// uploadPackage uploads a file that device tasks can install.
func uploadPackage(client *rms.Client, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	id, err := client.Files.Upload(context.Background(), &rms.FileUpload{
		Type:        rms.FileUploadTypeDeviceTaskManagerFile,
		Description: "tool 1.2.0",
		File:        f,
		FileName:    "tool_1.2.0_mipsel_24kc.ipk",
	})
	if err != nil {
		return err
	}
	fmt.Println("uploaded as file", id)
	return nil
}

func ExampleDevicesService_Reboot() {
	client := rms.New(os.Getenv("TELTONIKA_RMS_TOKEN"))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	ids := []int64{1234567, 1234568}
	job, err := client.Devices.Reboot(ctx, ids)
	if err != nil {
		fmt.Println(err)
		return
	}
	// Wait returns when every device has an outcome. A device that is not connected to
	// RMS ends with the status "warning" and the error code -91.
	report, err := job.Wait(ctx, &rms.WaitOptions{Devices: ids})
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, id := range report.Devices() {
		last, _ := report.Last(id)
		fmt.Println(id, last.Status, last.Value)
	}
}

// Code that uses the client can be tested against a fake RMS.
func Example_testServer() {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"success":true,"data":[{"id":7,"serial":"1100000001"}],"meta":{"total":1}}`)
	}))
	defer srv.Close()
	// RetryPolicy{} turns retries off, so an error answer fails at once.
	client := rms.New("test-token", rms.WithBaseURL(srv.URL), rms.WithRetryPolicy(rms.RetryPolicy{}))

	page, err := client.Devices.List(context.Background(), nil)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(page.Total, page.Items[0].ID, page.Items[0].Serial)
	// Output: 1 7 1100000001
}
