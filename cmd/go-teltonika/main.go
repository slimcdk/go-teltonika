// Command go-teltonika calls the Teltonika RMS API, and a device's own web API, from the
// command line.
//
//	export TELTONIKA_RMS_TOKEN='<personal access token>'
//	go-teltonika devices list --all
//	go-teltonika devices command 1234567 uptime --wait
//	go-teltonika api GET /devices -q status=online
//
// Results go to stdout as JSON; messages and errors go to stderr.
package main

import "os"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
