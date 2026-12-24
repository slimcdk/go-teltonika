[Overview](../README.md) · [In your code](integration.md) · **Command line** · [Reference](https://pkg.go.dev/github.com/slimcdk/go-teltonika)

# The command line tool

`go-teltonika` does from a shell what the packages do in Go: it lists and restarts devices in RMS,
runs commands on them, moves files, and talks to a device on the network without RMS. What it prints is
JSON, so it fits into scripts.

- [Install](#install)
- [Sign in](#sign-in)
- [What it prints](#what-it-prints)
- [Actions that take a while](#actions-that-take-a-while)
- [Every command](#every-command)
- [Recipes](#recipes)

## Install

With Go 1.26 or newer:

```sh
go install github.com/slimcdk/go-teltonika/cmd/go-teltonika@latest
```

Or take a finished program for Linux, macOS or Windows from the
[releases](https://github.com/slimcdk/go-teltonika/releases), and put it on your `PATH`. It runs on
Teltonika's own routers too: `linux_mipsle` on those with a little-endian MIPS processor, such as the
RUT204, and `linux_arm` on those with an ARM processor, such as the RUTX11.

Every command has `--help`, with its options and examples:

```sh
go-teltonika --help
go-teltonika devices --help
go-teltonika devices list --help
```

`go-teltonika completion bash` prints a script that lets the shell complete commands and options; there is
one for `zsh`, `fish` and `powershell` too, and `go-teltonika completion bash --help` says how to load it.

## Sign in

The commands for RMS take a personal access token. Create it in RMS under *Account settings → API access*,
with the permissions that you need, such as `devices:read`
([Teltonika's list](https://developers.rms.teltonika-networks.com/pages/scopes.html)), and put it in the
environment, here in bash or zsh:

```sh
read -rs TELTONIKA_RMS_TOKEN && export TELTONIKA_RMS_TOKEN
go-teltonika whoami
```

The first line shows nothing: paste the token, and press Enter.

`--token` takes one as well, but then it is in the shell's history, and other users of the computer can see
it while the command runs.

The commands under `device` talk to the device itself, with its own password in
`TELTONIKA_DEVICE_PASSWORD` or in a file for `--password-file`. They also need the fingerprint of the
device's certificate, which no authority vouches for: see
[`device`](#a-device-on-the-network-without-rms).

## What it prints

- **The answer goes to stdout as JSON,** with RMS's own names for the fields, also those that Teltonika
  has not documented. The messages of a job have only the fields that the program knows, and so have
  `device info`, `packages`, `rms` and `upload-package`; `device api` prints all that the device sent.
- **It is what RMS has in `data`.** RMS wraps nearly every answer as
  `{"success": true, "data": …, "meta": …}`. `null` means that the answer had no `data`. A few answers have
  their fields beside `success` instead: `whoami` prints that one whole, and `api /user` prints `null`.
- **Messages and errors go to stderr,** so a file or the next program gets the answer alone.
- **The exit status** is 0 when all went well and 1 when something failed. With `--wait`, and for
  `job wait`, it also tells whether the action worked on every device. Without them it only says that RMS
  took the request.
- **`--compact`** puts the answer on one line.

A request that RMS cannot take right now is sent again up to twice. An action such as a restart is never
sent twice, unless RMS has said that it did not take the first one.

## Actions that take a while

RMS carries out commands, restarts and the like in the background, and answers at once with a *channel*.
There are two ways to learn how it went:

```sh
# Wait for it. The exit status tells whether it worked on every device.
go-teltonika devices command 1234567 uptime --wait

# Or go on, and ask later. RMS keeps the channel for 20 minutes.
go-teltonika devices reboot 1234567
go-teltonika job wait private-0123456789
```

The outcome has the messages of each device by its ID, the oldest first. The last one says how it ended:

```json
{
  "1234567": [
    { "status": "pending", "type": "text", "value": "…" },
    { "status": "completed", "type": "text", "value": " 10:41:07 up 3 days, …" }
  ]
}
```

`warning` and `error` mean that it failed. A device that is not connected to RMS gives a `warning`.

## Every command

<!-- The commands. After a change: go test ./cmd/go-teltonika -run TestGuide -update -->

| Command | |
|---|---|
| [`devices add`](#devices-add) | Register a device in RMS |
| [`devices command`](#devices-command) | Run a shell command on a device |
| [`devices get`](#devices-get) | Show a device |
| [`devices list`](#devices-list) | List devices |
| [`devices reboot`](#devices-reboot) | Reboot devices |
| [`devices tag`](#devices-tag) | Give devices tags, which run the tags' actions |
| [`devices untag`](#devices-untag) | Take tags from devices (without --tag: every tag) |
| [`files download`](#files-download) | Download a file |
| [`files list`](#files-list) | List every file |
| [`files upload`](#files-upload) | Upload a file, and print its ID |
| [`job status`](#job-status) | Show a job's messages so far |
| [`job wait`](#job-wait) | Wait until a job has ended on every device, and show its messages |
| [`tags list`](#tags-list) | List every tag |
| [`tasks groups`](#tasks-groups) | List every task group |
| [`tasks run`](#tasks-run) | Run a task group on devices |
| [`companies list`](#companies-list) | List every company the token can see |
| [`credits summary`](#credits-summary) | Show the company's credits and monitored devices |
| [`whoami`](#whoami) | Show the user the token belongs to |
| [`api`](#api) | Send any request to the RMS API |
| [`device api`](#device-api) | Send any request to the device's API |
| [`device fingerprint`](#device-fingerprint) | Print the SHA-256 fingerprint of the device's certificate |
| [`device info`](#device-info) | Show the device's name, model and API version (no login) |
| [`device packages`](#device-packages) | List the packages installed through the Package Manager |
| [`device reboot`](#device-reboot) | Reboot the device |
| [`device rms`](#device-rms) | Show the device's connection to RMS, and why it fails if it does |
| [`device status`](#device-status) | Show the device's serial number, MAC addresses, firmware and hardware |
| [`device upload-package`](#device-upload-package) | Upload a Package Manager archive, and install it with --install |

Every command takes these options. `--token` and `--base-url` are for RMS and mean nothing to `device`:

| Option | |
|---|---|
| `--base-url URL` | the URL of the API (default https://api.rms.teltonika-networks.com) |
| `--compact` | write JSON on one line |
| `--token token` | a personal access token (default $TELTONIKA_RMS_TOKEN) |
| `-h`, `--help` | show what the command does, its options and examples |

## Devices in RMS

### `devices add`

`add` registers a device in RMS by its serial number, its LAN MAC address (routers) or
IMEI (TRB gateways), and its admin password, which RMS checks when the device connects.
The password comes from --password-file or TELTONIKA_DEVICE_PASSWORD. RMS blocks a device
for a day after repeated wrong passwords.

Tags given with --tag run their actions, such as a task group, once the device connects.

```sh
go-teltonika devices add [flags]
```

| Option | |
|---|---|
| `--company ID` | ID of the company it belongs to (default: the token's) |
| `--imei number` | the IMEI number, for TRB gateways |
| `--mac address` | the LAN MAC address, for routers |
| `--name name` | its name in RMS (default: one that RMS makes) |
| `--password-file file` | a file with the device's admin password |
| `--serial number` | the serial number (required) |
| `--series series` | the series: rut, trb, tcr, tap, tsw, otd, dap, swm, atrm, cap, ebg or teg (default rut) |
| `--tag ID` | ID of a tag to give it; repeatable |
| `--timeout time` | with --wait: the longest time to wait, such as 30s or 10m (default 5m) |
| `--wait` | wait for the outcome and print it |

For example:

```sh
go-teltonika devices add --serial 1100000001 --mac 00:11:22:33:44:55 --password-file password.txt --wait
```

### `devices command`

`command` runs a shell command on the device through RMS. The device must be connected
to RMS. Put a command that has options of its own after --. Its words are then joined by
spaces, so quote it as a whole when it has quotes, a | or a ; of its own.

With --wait the output is in "value" of the device's last message. RMS sees the command and
its output, so leave passwords out of both.

```sh
go-teltonika devices command ID COMMAND... [flags]
```

| Option | |
|---|---|
| `--timeout time` | with --wait: the longest time to wait, such as 30s or 10m (default 5m) |
| `--wait` | wait for the outcome and print it |

For example:

```sh
go-teltonika devices command 1234567 uptime --wait
go-teltonika devices command 1234567 --wait -- df -h /overlay
go-teltonika devices command 1234567 --wait 'logread | grep "my program"'
```

### `devices get`

`get` shows everything that RMS tells about one device. ID is the one in RMS, which
"devices list" shows.

```sh
go-teltonika devices get ID [flags]
```

For example:

```sh
go-teltonika devices get 1234567
```

### `devices list`

`list` shows the devices in RMS: 10 of them, unless --limit or --all says otherwise. When
there are more, a message says how many. The filters narrow the list down, and can be
combined.

```sh
go-teltonika devices list [flags]
```

| Option | |
|---|---|
| `--all` | show every device, however many there are |
| `--company ID` | only devices of the company that has this ID |
| `--limit number` | the number of devices to show (default: 10, which is RMS's) |
| `--model model` | only devices of this model, such as RUT204 |
| `--offset number` | the number of devices to skip |
| `--search text` | only devices that match this text |
| `--status status` | only devices with this status: online, offline or not_activated |
| `--tag ID` | only devices with the tag that has this ID |

For example:

```sh
go-teltonika devices list --all
go-teltonika devices list --status offline --all
go-teltonika devices list --model RUT204 --tag 7
go-teltonika devices list --search 1100000001
```

### `devices reboot`

`reboot` restarts one or more devices through RMS. They must be connected to it. With --wait
it waits for the outcome on every device, and fails if one of them failed.

```sh
go-teltonika devices reboot ID... [flags]
```

| Option | |
|---|---|
| `--timeout time` | with --wait: the longest time to wait, such as 30s or 10m (default 5m) |
| `--wait` | wait for the outcome and print it |

For example:

```sh
go-teltonika devices reboot 1234567 --wait
go-teltonika devices reboot 1234567 2345678
```

### `devices tag`

`tag` puts the tags from --tag on every device that is named. A tag can have actions, such as
a task group, and RMS runs them on a device that gets it.

```sh
go-teltonika devices tag DEVICE... [flags]
```

| Option | |
|---|---|
| `--tag ID` | ID of a tag; repeatable |

For example:

```sh
go-teltonika devices tag 1234567 2345678 --tag 7 --tag 9
```

### `devices untag`

`untag` takes the tags from --tag off every device that is named. Without --tag it takes every tag
that they have.

```sh
go-teltonika devices untag DEVICE... [flags]
```

| Option | |
|---|---|
| `--tag ID` | ID of a tag; repeatable |

For example:

```sh
go-teltonika devices untag 1234567 --tag 7
```

### `files download`

`download` writes a file from RMS to the current folder, under the name it has there. A
file that has this name already is overwritten. -o chooses another name, or - for stdout.

```sh
go-teltonika files download ID [flags]
```

| Option | |
|---|---|
| `-o`, `--output file` | the file to write, or - for stdout (default: its name in RMS) |

For example:

```sh
go-teltonika files download 4711
go-teltonika files download 4711 -o backup.tar.gz
```

### `files list`

`list` shows every file that is stored in RMS, with the ID for "files download".

```sh
go-teltonika files list
```

### `files upload`

`upload` stores a file in RMS. --type says what it is: a configuration backup
(config), a firmware image (firmware), or a file for task groups to put on devices
(device_task_manager_file).

```sh
go-teltonika files upload PATH [flags]
```

| Option | |
|---|---|
| `--company ID` | ID of the company to store it for (default: the token's) |
| `--description text` | a text to show beside it in RMS |
| `--type type` | the type of file: config, firmware or device_task_manager_file (default device_task_manager_file) |

For example:

```sh
go-teltonika files upload package.ipk --description "Version 1.4"
go-teltonika files upload backup.tar.gz --type config
```

### `job status`

`status` shows what a job has reported until now, device by device, and does not wait.
CHANNEL is what the command that started the job printed. RMS keeps it for 20 minutes. It
fails with 404 until the first message has come, and once the channel is gone.

```sh
go-teltonika job status CHANNEL [flags]
```

For example:

```sh
go-teltonika job status private-0123456789
```

### `job wait`

`wait` follows a job until it has ended on every device, prints its messages and fails if
a device failed. RMS reports on a device when its action starts, so name the devices with
--device when there are several, or one that starts late is left out. It waits two minutes at
most for the first message.

```sh
go-teltonika job wait CHANNEL [flags]
```

| Option | |
|---|---|
| `--device ID` | IDs of the devices to wait for (default: every device the job reports on) |
| `--timeout time` | the longest time to wait, such as 30s or 10m (default 5m) |

For example:

```sh
go-teltonika job wait private-0123456789
go-teltonika job wait private-0123456789 --device 1234567,2345678 --timeout 10m
```

### `tags list`

`list` shows every tag, with the ID for --tag in other commands.

```sh
go-teltonika tags list
```

### `tasks groups`

`groups` shows every task group, with the ID for "tasks run".

```sh
go-teltonika tasks groups
```

### `tasks run`

`run` starts a task group, such as a file to put on the device and a command to install it,
on one or more devices. GROUP is its ID, which "tasks groups" shows. The devices must be
connected to RMS.

```sh
go-teltonika tasks run GROUP DEVICE... [flags]
```

| Option | |
|---|---|
| `--timeout time` | with --wait: the longest time to wait, such as 30s or 10m (default 5m) |
| `--wait` | wait for the outcome and print it |

For example:

```sh
go-teltonika tasks run 140000 1234567 2345678 --wait
```

## The account in RMS

### `companies list`

`list` shows every company the token can see, with the ID for --company in other commands.

```sh
go-teltonika companies list
```

### `credits summary`

`summary` shows the company's credits, its monitored devices and how long the credits last.

```sh
go-teltonika credits summary
```

### `whoami`

`whoami` shows the user the token belongs to: the quickest way to see that a token works.

```sh
go-teltonika whoami
```

## Anything else in RMS

### `api`

`api` sends a JSON request to any endpoint of the RMS API and prints the answer's "data".
Use it for what has no command of its own. It cannot upload or download files.

METHOD defaults to GET, or to POST when -d is given. PATH is relative to the API's base
URL, such as /devices/1234567. -d takes a JSON body, or @file to read one. A list has 10
entries unless a limit is given, and --meta shows how many there are in all. A request that
starts a background job prints the job's channel on stderr.

Teltonika lists the endpoints at https://developers.rms.teltonika-networks.com/pages/api.html.

```sh
go-teltonika api [METHOD] PATH [flags]
```

| Option | |
|---|---|
| `-d`, `--data JSON` | the body as JSON, or @file to read it from |
| `--meta` | print {"data", "meta"} instead of the data alone |
| `-q`, `--query KEY=VALUE` | a query parameter as KEY=VALUE; repeatable |

For example:

```sh
go-teltonika api /devices -q status=online -q limit=100
go-teltonika api PUT /devices/1234567 -d '{"name":"Router 7"}'
go-teltonika api POST /devices/1234567/command -d '{"command":"uptime"}'
```

## A device on the network, without RMS

`device` talks to the local web API of a Teltonika device that runs RutOS, at
https://HOST/api, without RMS.

The password comes from TELTONIKA_DEVICE_PASSWORD or --password-file. The device's
certificate is self-signed: pin it with --fingerprint, which "device fingerprint" reads,
or accept it once with --trust-on-first-use. The password is sent over HTTPS
only, unless --insecure-http allows a device that has HTTPS turned off.

| Option | |
|---|---|
| `--fingerprint SHA-256` | the SHA-256 fingerprint of the device's certificate (see "device fingerprint") |
| `-H`, `--host address` | the device's address, such as 192.168.1.1 (required) |
| `--insecure-http` | log in over HTTP without encryption, for a device with HTTPS turned off, whose address is then http://192.168.1.1: the network can read the password |
| `--password-file file` | a file with the password (default $TELTONIKA_DEVICE_PASSWORD) |
| `--trust-on-first-use` | accept the certificate the device presents, and print its fingerprint |
| `--username account` | the account to log in with (default admin) |

### `device api`

`api` sends a request to the device's API and prints the answer's "data". PATH is
relative to /api. METHOD defaults to GET, or to POST when -d is given. Most endpoints that
change something take their body wrapped as {"data": {...}}; -d sends it exactly as given.

Teltonika lists the endpoints of each firmware version at https://developers.teltonika-networks.com.

```sh
go-teltonika device api [METHOD] PATH [flags]
```

| Option | |
|---|---|
| `-d`, `--data JSON` | the body as JSON, sent as it is |

For example:

```sh
go-teltonika device api /system/device/status -H 192.168.1.1 --fingerprint …
go-teltonika device api PUT /date_time/ntp/client/config/ntpclient -d '{"data":{"interval":"3600"}}' -H …
```

### `device fingerprint`

`fingerprint` reads the certificate that the device presents and prints its fingerprint, for
--fingerprint in the other commands. It needs no password. Read it where nobody can come
between, such as over a cable to the device.

```sh
go-teltonika device fingerprint -H 192.168.1.1
```

### `device info`

`info` shows the device's name, model and API version. It needs no password.

```sh
go-teltonika device info -H 192.168.1.1 --trust-on-first-use
```

### `device packages`

`packages` lists what is installed through the device's Package Manager, with the versions.

```sh
go-teltonika device packages -H 192.168.1.1 --fingerprint AB:CD:…
```

### `device reboot`

`reboot` restarts the device at once. It cannot be reached until it has started again.

```sh
go-teltonika device reboot -H 192.168.1.1 --fingerprint AB:CD:…
```

### `device rms`

`rms` shows whether the device has contact with RMS, seen from the device, and why not if it has none.

```sh
go-teltonika device rms -H 192.168.1.1 --fingerprint AB:CD:…
```

### `device status`

`status` shows the device's serial number, MAC addresses, firmware and hardware. What "devices add"
needs of a router is in "mnfinfo": "serial", and "mac", which is the LAN's.

```sh
go-teltonika device status -H 192.168.1.1 --fingerprint AB:CD:…
```

### `device upload-package`

`upload-package` puts an archive for the Package Manager on the device, and prints which
packages are in it. With --install it installs them too. It fails if the device refuses one.

```sh
go-teltonika device upload-package ARCHIVE [flags]
```

| Option | |
|---|---|
| `--install` | install the uploaded packages |

For example:

```sh
go-teltonika device upload-package package.tar.gz --install -H 192.168.1.1 --fingerprint AB:CD:…
```

<!-- The end of the commands. -->

## Recipes

They use [`jq`](https://jqlang.org) to pick from the answers.

```sh
# The devices that are offline: ID, name and serial number, for a spreadsheet
go-teltonika devices list --status offline --all | jq -r '.[] | [.id, .name, .serial] | @csv' > offline.csv

# How many devices have which firmware
go-teltonika devices list --all | jq -r '.[].firmware' | sort | uniq -c | sort -rn

# Run a command on every RUT204 that is online, one after the other
for id in $(go-teltonika devices list --model RUT204 --status online --all | jq '.[].id'); do
  go-teltonika devices command "$id" uptime --wait --compact || echo "device $id failed" >&2
done

# What a command wrote, as text
go-teltonika devices command 1234567 uptime --wait | jq -r '.[][-1].value'

# How many devices there are, without fetching them
go-teltonika api /devices -q limit=1 --meta | jq .meta.total

# Install a package on a router on the network. Its password is in TELTONIKA_DEVICE_PASSWORD. Read the
# fingerprint of its certificate over a cable
fingerprint=$(go-teltonika device fingerprint -H 192.168.1.1 | jq -r .fingerprint)
go-teltonika device upload-package package.tar.gz --install -H 192.168.1.1 --fingerprint "$fingerprint"
```
