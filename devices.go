package rms

import (
	"context"
	"errors"
	"time"
)

// Device status values, as RMS reports them in Device.Status.
const (
	DeviceOffline int64 = 0
	DeviceOnline  int64 = 1
	DevicePending int64 = 2
)

// Online reports whether RMS sees the device as connected.
func (d *Device) Online() bool {
	return d.Status != nil && *d.Status == DeviceOnline
}

// LastConnection returns when the device last connected to RMS, and false if it never
// has.
func (d *Device) LastConnection() (time.Time, bool) {
	t, err := ParseTime(d.LastConnectionAt)
	if err != nil || t.IsZero() {
		return time.Time{}, false
	}
	return t, true
}

// RunCommand runs a shell command on a device through RMS, waits for it to end, and
// returns its output. A command that RMS could not run, for example because the device
// is not connected, gives an error naming the device. Bound the wait with ctx.
func (s *DevicesService) RunCommand(ctx context.Context, id int64, command string, opts ...RequestOption) (string, error) {
	job, err := s.ExecuteCommand(ctx, id, &DevicesExecuteCommandRequest{Command: command}, opts...)
	if err != nil {
		return "", err
	}
	report, err := job.Wait(ctx, &WaitOptions{Devices: []int64{id}})
	if err != nil {
		return "", err
	}
	if err := report.Err(); err != nil {
		return "", err
	}
	last, ok := report.Last(id)
	if !ok {
		return "", errors.New("rms: the command ended without output")
	}
	return last.Value, nil
}

// Reboot reboots devices through RMS. Follow the returned Job to see each device's
// outcome.
func (s *DevicesService) Reboot(ctx context.Context, ids []int64, opts ...RequestOption) (*Job, error) {
	return s.ExecuteAction(ctx, &DevicesExecuteActionRequest{Action: DevicesExecuteActionRequestActionReboot, DeviceID: ids}, opts...)
}
