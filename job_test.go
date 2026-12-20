package rms_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	rms "github.com/slimcdk/go-teltonika-rms"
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
