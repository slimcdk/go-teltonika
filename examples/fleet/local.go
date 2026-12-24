package fleet

import (
	"context"
	"errors"
	"fmt"

	"github.com/slimcdk/go-teltonika/device"
)

// Enroll reads the certificate of a router that is being set up. Do it once, over a cable, and keep the
// fingerprint beside the router's address.
func Enroll(ctx context.Context, address string) (fingerprint string, err error) {
	return device.FetchFingerprint(ctx, address)
}

// SerialNumber asks a router on the network for its serial number, without RMS. It gives the password to no
// other device than the one that Enroll saw.
func SerialNumber(ctx context.Context, address, password, fingerprint string) (string, error) {
	router, err := device.New(address, device.WithPassword(password), device.WithFingerprint(fingerprint))
	if err != nil {
		return "", err
	}
	status, err := router.SystemStatus(ctx)
	if _, changed := errors.AsType[*device.FingerprintError](err); changed {
		return "", fmt.Errorf("%s has another certificate than when it was set up; was it reset or replaced? %w", address, err)
	}
	if err != nil {
		return "", err
	}
	return status.Manufacturing.Serial, nil
}
