// Command go-teltonika-rms calls the Teltonika RMS API from the command line.
//
//	export TELTONIKA_RMS_TOKEN='<personal access token>'
//	go-teltonika-rms devices list --all
//	go-teltonika-rms devices command 1234567 uptime --wait
//	go-teltonika-rms api GET /devices -q status=online
//
// Results go to stdout as JSON; messages and errors go to stderr.
package main

import "os"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
