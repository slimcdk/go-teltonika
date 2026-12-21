package rms_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slimcdk/go-teltonika/rms"
)

func TestJobWaitPollsUntilEveryDeviceHasEnded(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/status/channel/private-1" {
			t.Errorf("path = %s", r.URL.Path)
		}
		switch polls.Add(1) {
		case 1:
			// The channel does not exist until the first message.
			writeJSON(w, 404, `{"success":false,"errors":[{"code":"CHANNEL_NOT_FOUND","message":"Channel does not exist or is expired."}]}`)
		case 2:
			writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"pending","type":"text","value":"Sending custom command..."}]}}`)
		default:
			writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"pending","type":"text","value":"Sending custom command..."},{"status":"completed","type":"text","value":" 21:00:00 up 3 days"}],"8":[{"status":"warning","type":"text","value":"Failed to find assigned broker.","errorcode":-91}]}}`)
		}
	})
	job := c.Job("private-1")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rep, err := job.Wait(ctx, &rms.WaitOptions{Devices: []int64{7, 8}, MaxInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if m, _ := rep.Last(7); m.Status != "completed" || !strings.Contains(m.Value, "up 3 days") || m.Failed() {
		t.Errorf("device 7 = %+v", m)
	}
	if m, _ := rep.Last(8); !m.Failed() || m.ErrorCode != -91 {
		t.Errorf("device 8 = %+v", m)
	}
	err = rep.Err()
	if err == nil || !strings.Contains(err.Error(), "device 8: Failed to find assigned broker. (error code -91)") || strings.Contains(err.Error(), "device 7") {
		t.Errorf("Err() = %v", err)
	}
	if got := rep.Devices(); len(got) != 2 || got[0] != 7 {
		t.Errorf("Devices() = %v", got)
	}
}

func TestJobWaitReportsAnExpiredChannel(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if polls.Add(1) == 1 {
			writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"pending","value":"…"}]}}`)
			return
		}
		writeJSON(w, 404, `{"success":false,"errors":[{"code":"CHANNEL_NOT_FOUND","message":"expired"}]}`)
	})
	rep, err := c.Job("private-2").Wait(context.Background(), &rms.WaitOptions{MaxInterval: time.Millisecond})
	if !errors.Is(err, rms.ErrJobExpired) || !errors.Is(err, rms.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if len(rep.Device(7)) != 1 {
		t.Errorf("the last report was lost: %v", rep)
	}
}

func TestJobWaitGivesUpWhenTheChannelNeverAppears(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 404, `{"success":false,"errors":[{"code":"RESOURCE_NOT_FOUND","message":"Resource not found."}]}`)
	})
	_, err := c.Job("private-3").Wait(context.Background(), &rms.WaitOptions{MaxInterval: time.Millisecond, StartTimeout: 20 * time.Millisecond})
	if !errors.Is(err, rms.ErrJobNotStarted) {
		t.Fatalf("err = %v", err)
	}
}

func TestJobWaitStopsWithTheContext(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"pending","value":"…"}]}}`)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	rep, err := c.Job("private-4").Wait(ctx, &rms.WaitOptions{MaxInterval: time.Millisecond})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if len(rep) != 1 {
		t.Errorf("report = %v", rep)
	}
}

func newServer(t *testing.T, h http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestStatusChannelsHaveTheirOwnHost(t *testing.T) {
	var hit atomic.Bool
	statusURL := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		hit.Store(true)
		writeJSON(w, 200, `{"success":true,"data":{"7":[{"status":"completed","value":"ok","type":"text"}]}}`)
	})
	apiURL := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("the status request went to the API host: %s", r.URL.Path)
	})
	c := rms.New("t", rms.WithBaseURL(apiURL), rms.WithStatusURL(statusURL))
	if _, err := c.Job("private-5").Status(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !hit.Load() {
		t.Error("the status host was not asked")
	}
}

func TestJobWithoutChannel(t *testing.T) {
	c := rms.New("t")
	if _, err := c.Job("").Status(context.Background()); err == nil {
		t.Error("Status of a job without channel did not fail")
	}
}

// statusOf answers a status channel with the devices that have reported by each poll.
func statusOf(polls *atomic.Int32, byPoll ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/status/channel/") {
			writeJSON(w, 200, `{"success":true,"meta":{"channel":"private-9"}}`)
			return
		}
		n := int(polls.Add(1))
		writeJSON(w, 200, `{"success":true,"data":{`+byPoll[min(n, len(byPoll))-1]+`}}`)
	}
}

const (
	device1Done = `"1":[{"status":"completed","type":"text","value":"ok"}]`
	device2Done = `"2":[{"status":"completed","type":"text","value":"ok"}]`
)

// RMS reports on each device as its action starts. A job for two devices must not end
// when the first one has, before the second has reported at all.
func TestWaitWaitsForTheDevicesTheRequestNamed(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, statusOf(&polls, device1Done, device1Done, device1Done+","+device2Done))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	job, err := c.Devices.Reboot(ctx, []int64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(job.Devices, []int64{1, 2}) {
		t.Fatalf("job.Devices = %v, want the request's devices", job.Devices)
	}
	rep, err := job.Wait(ctx, &rms.WaitOptions{MaxInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Devices(); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("Wait returned after %d polls with devices %v, want both", polls.Load(), got)
	}
}

func TestJobsKnowTheDeviceInTheirPath(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, statusOf(&polls, device1Done))
	job, err := c.Devices.ExecuteCommand(context.Background(), 1, &rms.DevicesExecuteCommandRequest{Command: "uptime"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(job.Devices, []int64{1}) {
		t.Errorf("job.Devices = %v, want the device in the path", job.Devices)
	}
}

// A job from a channel alone knows no devices: Wait then ends with what has reported,
// unless the Job or the options name the devices.
func TestWaitWithoutDevices(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	opts := &rms.WaitOptions{MaxInterval: time.Millisecond}

	var polls atomic.Int32
	c := newTestClient(t, statusOf(&polls, device1Done, device1Done+","+device2Done))
	rep, err := c.Job("private-9").Wait(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Devices(); !slices.Equal(got, []int64{1}) {
		t.Errorf("without devices: Wait returned %v, want what had reported", got)
	}

	polls.Store(0)
	job := c.Job("private-9")
	job.Devices = []int64{1, 2}
	rep, err = job.Wait(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := rep.Devices(); !slices.Equal(got, []int64{1, 2}) {
		t.Errorf("with the Job's devices set: Wait returned %v, want both", got)
	}
}

// Should a channel report under other keys than the request's devices, Wait must end
// when what it reports has ended, not wait for devices that never appear.
func TestWaitEndsWhenTheChannelReportsUnderOtherKeys(t *testing.T) {
	var polls atomic.Int32
	c := newTestClient(t, statusOf(&polls, `"hub-4":[{"status":"completed","type":"text","value":"ok"}]`))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	job, err := c.Devices.Reboot(ctx, []int64{1, 2})
	if err != nil {
		t.Fatal(err)
	}
	rep, err := job.Wait(ctx, &rms.WaitOptions{MaxInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep) != 1 || polls.Load() != 1 {
		t.Errorf("report = %v after %d polls", rep, polls.Load())
	}

	// Devices that the caller names are waited for, whatever the channel reports.
	short, stop := context.WithTimeout(ctx, 50*time.Millisecond)
	defer stop()
	if _, err := job.Wait(short, &rms.WaitOptions{Devices: []int64{1}, MaxInterval: time.Millisecond}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Wait for a named device that never reports: err = %v, want the deadline", err)
	}
}

// A partly failed request still started its job: the method returns the result and
// the Job together with the error.
func TestPartialSuccessKeepsTheJob(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 207, `{"success":true,"data":[11,12],"meta":{"channel":"private-3"},"errors":[{"code":"DEVICE_NOT_FOUND","source":"13","message":"Device not found."}]}`)
	})
	ids, job, err := c.DevicePasswords.Upload(context.Background(), &rms.DevicePasswordsUploadRequest{})
	if !errors.Is(err, rms.ErrPartial) {
		t.Fatalf("err = %v, want ErrPartial", err)
	}
	if !slices.Equal(ids, []int64{11, 12}) || job == nil || job.Channel != "private-3" {
		t.Errorf("ids = %v, job = %+v; want the result and the job", ids, job)
	}
}
