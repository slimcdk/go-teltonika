package device

import (
	"context"
	"io"
	"net/http"

	"github.com/slimcdk/go-teltonika/internal/transport"
)

// Package is a package as the Package Manager reports it.
type Package struct {
	// Package is the package's name, which identifies it in other calls.
	Package string `json:"package"`
	// Name is the package's display name.
	Name string `json:"tlt_name"`
	// Description says what the package does.
	Description string `json:"description"`
	// InstalledVersion is set for an installed package.
	InstalledVersion string `json:"installed_version"`
	// Status is a constant such as "INSTALLED", "AVAILABLE", "PENDING" or "ERRORED".
	Status string `json:"type_str"`
	// Source names the feed the package comes from. RutOS reports it from 7.24 on.
	Source string `json:"src"`
	// Upgrade says the package can be upgraded from the server.
	Upgrade bool `json:"upgrade"`
	// Reboot and NetworkRestart say what installing the package requires.
	Reboot         bool `json:"reboot"`
	NetworkRestart bool `json:"network_restart"`
	// Messages are what the Package Manager reported about the package.
	Messages []PackageMessage `json:"messages"`
}

// PackageMessage is a message about a package's installation.
type PackageMessage struct {
	// Code identifies the message, and Message is its text.
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// InstalledPackages lists the packages installed through the Package Manager.
func (c *Client) InstalledPackages(ctx context.Context) ([]Package, error) {
	var out []Package
	if err := c.Do(ctx, http.MethodGet, "/package_manager/installed_packages/status", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// UploadedPackage describes a package the device accepted from an upload.
type UploadedPackage struct {
	// Package is the name to install it by.
	Package string `json:"package"`
	// Name is the package's display name.
	Name string `json:"name"`
	// Code is 0 when the package was uploaded.
	Code int `json:"code"`
	// MD5 and SHA256 are the checksums of the uploaded file, to compare with the
	// archive's.
	MD5    string `json:"checksum"`
	SHA256 string `json:"sha256"`
	// Verified says that Teltonika signed the package. Packages of one's own are not
	// verified.
	Verified bool `json:"verified"`
	// Reboot and NetworkRestart say what installing the package requires.
	Reboot         bool `json:"reboot"`
	NetworkRestart bool `json:"network_restart"`
}

// UploadPackage uploads a package archive to the Package Manager: a tar.gz with a
// "main" file that describes it and the .ipk files it installs. Install it afterwards
// with InstallPackage and custom set. The device accepts only archives whose "main"
// names its exact firmware version.
func (c *Client) UploadPackage(ctx context.Context, fileName string, archive io.Reader) ([]UploadedPackage, error) {
	body, err := transport.Multipart(nil, []transport.File{{Field: "file", Name: fileName, Content: archive}})
	if err != nil {
		return nil, err
	}
	var out []UploadedPackage
	if err := c.send(ctx, http.MethodPost, "/package_manager/actions/upload_package", body, &out, true); err != nil {
		return nil, err
	}
	return out, nil
}

// InstallPackage installs a package by name: from the device's feeds, or, with custom
// set, the package uploaded last with UploadPackage.
func (c *Client) InstallPackage(ctx context.Context, name string, custom bool) (*Package, error) {
	flag := "0"
	if custom {
		flag = "1"
	}
	var out Package
	if err := c.Do(ctx, http.MethodPost, "/package_manager/actions/install_package", Data(map[string]string{"package": name, "custom": flag}), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RemovePackage removes an installed package.
func (c *Client) RemovePackage(ctx context.Context, name string) error {
	return c.Do(ctx, http.MethodPost, "/package_manager/actions/remove_package", Data(map[string]string{"package": name}), nil)
}
