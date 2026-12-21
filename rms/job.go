package rms

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/slimcdk/go-teltonika/internal/lenient"
	"github.com/slimcdk/go-teltonika/internal/transport"
)

var (
	// ErrJobExpired is returned by Job.Wait when the status channel disappeared after
	// it had reported progress. RMS keeps a channel's messages for 20 minutes, after
	// which the outcome of devices that had not finished is unknown.
	ErrJobExpired = errors.New("rms: status channel expired")
	// ErrJobNotStarted is returned by Job.Wait when the status channel did not appear
	// within WaitOptions.StartTimeout.
	ErrJobNotStarted = errors.New("rms: status channel did not appear")
)

// Job is an action that RMS runs in the background, such as a command, a reboot or a
// configuration upload. RMS reports its progress per device on a status channel, and
// keeps each message for 20 minutes.
//
// Cancelling the context of Wait stops the waiting, not the action. A Job from
// Client.Job can be followed again later, for example by another process that only
// kept the channel.
type Job struct {
	// Channel identifies the job's status channel.
	Channel string
	// Devices lists the devices the action was started for, when the request named
	// them: by a device ID in its path, or by its body's "device_id". Wait waits for
	// these. It is empty when the request named devices another way, such as by a tag,
	// and for a Job from Client.Job, where it can be set.
	Devices []int64

	core *core
}

// StatusMessage is one progress message of a Job for one device.
type StatusMessage struct {
	// Status is "pending" while the action runs, then "completed" when it succeeded,
	// or "warning" or "error" when it did not.
	Status string `json:"status"`
	// Type is "text" when Value is text, or "file_id" when Value is the ID of a file
	// in RMS (see Files).
	Type string `json:"type"`
	// Value is the message's text, a command's output, or a file ID.
	Value string `json:"value"`
	// ErrorCode is RMS's code for a failure, such as -91 when the device is not
	// connected to RMS.
	ErrorCode int64 `json:"errorcode,omitempty"`
	// FileName names the file when Type is "file_id".
	FileName string `json:"file_name,omitempty"`
	// Progress is set while an action reports how far it has come.
	Progress *Progress `json:"progress,omitempty"`
}

// Progress tells how far an action has come: Value out of Total, in Suffix units.
type Progress struct {
	Value  float64 `json:"value"`
	Total  float64 `json:"total"`
	Suffix string  `json:"suffix"`
}

// Pending reports whether the message says the action still runs.
func (m StatusMessage) Pending() bool {
	return strings.EqualFold(m.Status, "pending")
}

// Failed reports whether the message says the action failed. RMS reports a failure
// as "error", or as "warning" with an error code, such as when the command could not
// reach the device.
func (m StatusMessage) Failed() bool {
	return strings.EqualFold(m.Status, "error") || strings.EqualFold(m.Status, "warning") || m.ErrorCode != 0
}

// StatusReport holds a Job's messages per device: the key is the device ID as RMS
// sends it, in decimal, and each device's messages come oldest first.
type StatusReport map[string][]StatusMessage

// Device returns the messages for the device with the given ID.
func (r StatusReport) Device(id int64) []StatusMessage {
	return r[strconv.FormatInt(id, 10)]
}

// Last returns the device's latest message.
func (r StatusReport) Last(id int64) (StatusMessage, bool) {
	msgs := r.Device(id)
	if len(msgs) == 0 {
		return StatusMessage{}, false
	}
	return msgs[len(msgs)-1], true
}

// Done reports whether the action has ended for every device in ids, or, when ids is
// empty, for every device the report has messages for. A device's action has ended
// when its latest message is not pending.
func (r StatusReport) Done(ids ...int64) bool {
	if len(ids) == 0 {
		if len(r) == 0 {
			return false
		}
		for _, msgs := range r {
			if len(msgs) == 0 || msgs[len(msgs)-1].Pending() {
				return false
			}
		}
		return true
	}
	for _, id := range ids {
		m, ok := r.Last(id)
		if !ok || m.Pending() {
			return false
		}
	}
	return true
}

// Err returns an error naming every device whose latest message says the action
// failed, or nil.
func (r StatusReport) Err() error {
	var errs []error
	for _, key := range r.keys() {
		msgs := r[key]
		if len(msgs) == 0 {
			continue
		}
		if m := msgs[len(msgs)-1]; m.Failed() {
			if m.ErrorCode != 0 {
				errs = append(errs, fmt.Errorf("rms: device %s: %s (error code %d)", key, m.Value, m.ErrorCode))
			} else {
				errs = append(errs, fmt.Errorf("rms: device %s: %s", key, m.Value))
			}
		}
	}
	return errors.Join(errs...)
}

// Devices returns the IDs of the devices the report has messages for, in ascending
// order. Keys that are not decimal numbers are left out.
func (r StatusReport) Devices() []int64 {
	ids := make([]int64, 0, len(r))
	for k := range r {
		if id, err := strconv.ParseInt(k, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

func (r StatusReport) keys() []string {
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Status reads the job's messages so far. Before the first message, and 20 minutes
// after the last one, RMS answers 404: the error then matches ErrNotFound.
func (j *Job) Status(ctx context.Context, opts ...RequestOption) (StatusReport, error) {
	if j.Channel == "" {
		return nil, errors.New("rms: the job has no status channel")
	}
	r := request{method: http.MethodGet, path: "/status/channel/" + url.PathEscape(j.Channel), base: j.core.statusURL, opts: opts}
	resp, err := j.core.send(ctx, r)
	if err != nil {
		return nil, err
	}
	env, decErr := transport.Decode[ErrorDetail](resp.Body)
	if resp.StatusCode >= 300 || (env != nil && env.Success != nil && !*env.Success) {
		return nil, newError(r, resp, env)
	}
	if decErr != nil {
		return nil, fmt.Errorf("rms: status channel %s: %w", j.Channel, decErr)
	}
	rep := StatusReport{}
	if transport.Present(env.Data) {
		if err := lenient.Unmarshal(env.Data, &rep); err != nil {
			return nil, fmt.Errorf("rms: status channel %s: %w", j.Channel, err)
		}
	}
	return rep, nil
}

// WaitOptions tunes Job.Wait.
type WaitOptions struct {
	// Devices lists the devices to wait for. When empty, Wait waits for the Job's
	// Devices.
	Devices []int64
	// MaxInterval caps the time between polls, which starts at a second and doubles.
	// 0 means 10 seconds.
	MaxInterval time.Duration
	// StartTimeout bounds the wait for the channel's first message. 0 means 2 minutes.
	StartTimeout time.Duration
}

// Wait polls the job's status channel until the action has ended for every device
// (see StatusReport.Done), the context ends, or the channel expires. It returns the
// last report it read, also with an error. A nil error means the action ended, not
// that it succeeded: check the report's Err.
//
// The devices are those of WaitOptions, else the Job's Devices. When neither names
// any, Wait can only wait for the devices that have reported so far, and returns as
// soon as all of those have ended: a device that reports later is then missing from
// the report. RMS reports on each device as its action starts, so name the devices
// whenever the action is for more than one.
//
// The Job's own Devices count once the channel has reported on one of them. Should a
// channel report under other keys than its request's devices, Wait ends when all it
// reports has ended, instead of waiting for devices that never appear.
//
// RMS answers 404 until the first message arrives, so Wait keeps polling on 404 for up
// to StartTimeout. A 404 after a message means the channel expired: the error then
// matches ErrJobExpired. Bound the wait with a context deadline, since an action for a
// device that stays offline does not end.
func (j *Job) Wait(ctx context.Context, opts *WaitOptions) (StatusReport, error) {
	var o WaitOptions
	if opts != nil {
		o = *opts
	}
	if o.MaxInterval <= 0 {
		o.MaxInterval = 10 * time.Second
	}
	if o.StartTimeout <= 0 {
		o.StartTimeout = 2 * time.Minute
	}
	devices, named := o.Devices, true
	if len(devices) == 0 {
		devices, named = j.Devices, false
	}
	start := time.Now()
	var last StatusReport
	for attempt := 0; ; attempt++ {
		rep, err := j.Status(ctx)
		switch {
		case err == nil:
			last = rep
			if ended(rep, devices, named) {
				return rep, nil
			}
		case errors.Is(err, ErrNotFound):
			if len(last) > 0 {
				return last, fmt.Errorf("%w: %w", ErrJobExpired, err)
			}
			if time.Since(start) > o.StartTimeout {
				return nil, fmt.Errorf("%w within %s: %w", ErrJobNotStarted, o.StartTimeout, err)
			}
		default:
			return last, err
		}
		wait := min(time.Second<<min(attempt, 6), o.MaxInterval)
		if err := transport.Sleep(ctx, wait); err != nil {
			return last, fmt.Errorf("rms: wait for status channel %s: %w", j.Channel, err)
		}
	}
}

// ended reports whether the action has ended for the devices to wait for. Devices that
// the caller named must all have ended. The Job's own devices must too, once the
// report has one of them; until then, and without devices, everything reported must
// have ended.
func ended(rep StatusReport, devices []int64, named bool) bool {
	if !named {
		known := slices.ContainsFunc(devices, func(id int64) bool {
			_, ok := rep.Last(id)
			return ok
		})
		if !known {
			return rep.Done()
		}
	}
	return rep.Done(devices...)
}
