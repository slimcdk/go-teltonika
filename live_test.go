//go:build live

// The live tests call the real RMS API. They need a personal access token:
//
//	TELTONIKA_RMS_TOKEN=... go test -tags live -run Live ./...
//
// Only reading calls run by default. TELTONIKA_RMS_TEST_DEVICE names a device ID to
// run a harmless command on (uptime) and to read per-device endpoints for.
package rms_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	rms "github.com/slimcdk/go-teltonika-rms"
)

func liveClient(t *testing.T) *rms.Client {
	t.Helper()
	token := os.Getenv("TELTONIKA_RMS_TOKEN")
	if token == "" {
		t.Skip("TELTONIKA_RMS_TOKEN is not set")
	}
	return rms.New(token)
}

// skipUnavailable turns errors that mean "not available to this account" into a skip,
// so the test checks decoding only where the API answers.
func skipUnavailable(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, rms.ErrForbidden) || errors.Is(err, rms.ErrNotFound) {
		t.Skipf("not available to this account: %v", err)
	}
	var e *rms.Error
	if errors.As(err, &e) && e.StatusCode == http.StatusBadRequest {
		t.Skipf("the endpoint needs parameters this test does not send: %v", err)
	}
}

func day(offset int) string {
	return rms.FormatTime(time.Now().AddDate(0, 0, offset))
}

func companyID(t *testing.T, c *rms.Client) int64 {
	t.Helper()
	u, err := c.Users.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return u.Company.ID
}

func TestLiveReadOnly(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	page := &struct{ Limit int64 }{Limit: 5}
	calls := map[string]func() error{
		"Users.Current":           func() error { _, err := c.Users.Current(ctx); return err },
		"Users.List":              func() error { _, err := c.Users.List(ctx, &rms.UsersListParams{Limit: page.Limit}); return err },
		"Users.ListInvitations":   func() error { _, err := c.Users.ListInvitations(ctx, nil); return err },
		"Companies.List":          func() error { _, err := c.Companies.List(ctx, &rms.CompaniesListParams{Limit: page.Limit}); return err },
		"Companies.DataPurchases": func() error { _, err := c.Companies.DataPurchaseHistory(ctx, nil); return err },
		"Roles.List":              func() error { _, err := c.Roles.List(ctx, nil); return err },
		"Credits.List":            func() error { _, err := c.Credits.List(ctx, nil); return err },
		"Credits.Summary":         func() error { _, err := c.Credits.Summary(ctx, nil); return err },
		"Credits.History":         func() error { _, err := c.Credits.History(ctx, nil); return err },
		"Credits.MoveHistory":     func() error { _, err := c.Credits.MoveHistory(ctx, nil); return err },
		"Credits.ListCodes":       func() error { _, err := c.Credits.ListCodes(ctx, nil); return err },
		"Tags.List":               func() error { _, err := c.Tags.List(ctx, nil); return err },
		"Files.List":              func() error { _, err := c.Files.List(ctx, nil); return err },
		"Images.List":             func() error { _, err := c.Images.List(ctx); return err },
		"Reports.List":            func() error { _, err := c.Reports.List(ctx, nil); return err },
		"Reports.ListGenerated":   func() error { _, err := c.Reports.ListGenerated(ctx, nil); return err },
		"Alerts.List":             func() error { _, err := c.Alerts.List(ctx, nil); return err },
		"Alerts.ListConfigs":      func() error { _, err := c.Alerts.ListConfigurations(ctx, nil); return err },
		"EmailConfigurations":     func() error { _, err := c.EmailConfigurations.List(ctx, nil); return err },
		"Automations.List":        func() error { _, err := c.Automations.List(ctx, nil); return err },
		"Statistics.Devices":      func() error { _, err := c.Statistics.Devices(ctx, "online", nil); return err },
		"Statistics.Online": func() error {
			_, err := c.Statistics.OnlineDevices(ctx, day(-7), day(0), companyID(t, c), nil)
			return err
		},
		"Devices.List": func() error { _, err := c.Devices.List(ctx, &rms.DevicesListParams{Limit: page.Limit}); return err },

		"Devices.ListLogs":        func() error { _, err := c.Devices.ListLogs(ctx, nil); return err },
		"Devices.VPNStatus":       func() error { _, err := c.Devices.VPNStatus(ctx, nil); return err },
		"DeviceAccess.Remote":     func() error { _, err := c.DeviceAccess.ListRemoteAccess(ctx, nil); return err },
		"DeviceAccess.Logs":       func() error { _, err := c.DeviceAccess.SessionLogs(ctx, day(-7), day(0), nil); return err },
		"DeviceConfigs.Templates": func() error { _, err := c.DeviceConfigurations.ListTemplates(ctx, nil); return err },
		"DeviceConfigs.Folders":   func() error { _, err := c.DeviceConfigurations.ListTemplateFolders(ctx, nil); return err },
		"DevicePasswords.Tasks":   func() error { _, err := c.DevicePasswords.ListTasks(ctx, nil); return err },
		"DeviceTasks.List":        func() error { _, err := c.DeviceTasks.List(ctx, nil); return err },
		"DeviceTasks.Groups":      func() error { _, err := c.DeviceTasks.ListGroups(ctx, nil); return err },
		"DeviceTasks.Logs":        func() error { _, err := c.DeviceTasks.ListLogs(ctx, nil); return err },
		"DeviceTasks.GroupLogs":   func() error { _, err := c.DeviceTasks.ListGroupLogs(ctx, nil); return err },
		"DeviceUpdates.Pending":   func() error { _, err := c.DeviceUpdates.Pending(ctx, nil); return err },
		"DataCollect.Configs":     func() error { _, err := c.DataCollect.ListConfigs(ctx); return err },
		"DataCollect.Fields":      func() error { _, err := c.DataCollect.Fields(ctx); return err },
		"Hotspots.List":           func() error { _, err := c.Hotspots.List(ctx, nil); return err },

		"VPN.ListHubs":        func() error { _, err := c.VPN.ListHubs(ctx, nil); return err },
		"VPN.ListUsers":       func() error { _, err := c.VPN.ListUsers(ctx, nil); return err },
		"VPN.HubZones":        func() error { _, err := c.VPN.HubZones(ctx); return err },
		"WANPlex.ListHubs":    func() error { _, err := c.WANPlex.ListHubs(ctx, nil); return err },
		"WANPlex.ListDevices": func() error { _, err := c.WANPlex.ListDevices(ctx, nil); return err },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			if err := call(); err != nil {
				skipUnavailable(t, err)
				t.Fatal(err)
			}
		})
	}
	if rl, ok := c.RateLimit(); ok {
		t.Logf("rate limit: %d of %d left, resets %s", rl.Remaining, rl.Limit, rl.Reset.Format(time.RFC3339))
	}
}

func TestLiveDevice(t *testing.T) {
	c := liveClient(t)
	idText := os.Getenv("TELTONIKA_RMS_TEST_DEVICE")
	if idText == "" {
		t.Skip("TELTONIKA_RMS_TEST_DEVICE is not set")
	}
	id, err := strconv.ParseInt(idText, 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	dev, err := c.Devices.Get(ctx, id, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("device %d: %s %s, firmware %s", dev.ID, dev.Model, dev.Serial, dev.Firmware)

	job, err := c.Devices.ExecuteCommand(ctx, id, &rms.DevicesExecuteCommandRequest{Command: "uptime"})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := job.Wait(ctx, &rms.WaitOptions{Devices: []int64{id}})
	if err != nil {
		t.Fatal(err)
	}
	last, _ := rep.Last(id)
	t.Logf("uptime: status %s, %q", last.Status, last.Value)
	if err := rep.Err(); err != nil {
		if last.ErrorCode == -91 {
			t.Skipf("the device is not connected to RMS: %v", err)
		}
		t.Fatal(err)
	}
	if last.Value == "" {
		t.Error("the command returned no output")
	}
}
