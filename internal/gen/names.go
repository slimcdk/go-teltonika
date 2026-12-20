package main

import (
	"strings"
	"unicode"
)

// initialisms are written in capitals in Go identifiers, as Go's style asks.
var initialisms = map[string]string{
	"acl": "ACL", "api": "API", "apn": "APN", "ascii": "ASCII", "cli": "CLI", "cpu": "CPU",
	"csv": "CSV", "ddns": "DDNS", "dhcp": "DHCP", "dns": "DNS", "eid": "EID", "esim": "ESIM",
	"fota": "FOTA", "gps": "GPS", "gsm": "GSM", "hex": "Hex", "html": "HTML", "http": "HTTP",
	"https": "HTTPS", "iccid": "ICCID", "id": "ID", "ids": "IDs", "imei": "IMEI", "imsi": "IMSI",
	"io": "IO", "ip": "IP", "ipv4": "IPv4", "ipv6": "IPv6", "json": "JSON", "l2tp": "L2TP",
	"lac": "LAC", "lan": "LAN", "lte": "LTE", "mac": "MAC", "mcc": "MCC", "mnc": "MNC",
	"mqtt": "MQTT", "mtu": "MTU", "nat": "NAT", "ntp": "NTP", "oauth": "OAuth", "pdf": "PDF",
	"pin": "PIN", "pdp": "PDP", "puk": "PUK", "qr": "QR", "rms": "RMS", "rscp": "RSCP",
	"rsrp": "RSRP", "rsrq": "RSRQ", "sim": "SIM", "sinr": "SINR", "sms": "SMS", "smtp": "SMTP",
	"snmp": "SNMP", "ssh": "SSH", "ssid": "SSID", "ssl": "SSL", "tcp": "TCP", "tls": "TLS",
	"ttl": "TTL", "udp": "UDP", "ui": "UI", "uid": "UID", "uri": "URI", "url": "URL",
	"usb": "USB", "utc": "UTC", "uuid": "UUID", "vlan": "VLAN", "vpn": "VPN", "wan": "WAN",
	"webui": "WebUI", "wifi": "WiFi", "wlan": "WLAN", "xml": "XML", "zip": "ZIP", "2fa": "2FA",
}

// words splits an identifier from the documents, such as "device_task_groups",
// "deviceTaskGroups", "ne:status" or "2_5_gigabit_port", into lower-case words.
func words(s string) []string {
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	rs := []rune(s)
	for i, r := range rs {
		switch {
		case r == '_' || r == '-' || r == ' ' || r == ':' || r == '.' || r == '/' || r == '{' || r == '}' || r == '[' || r == ']':
			flush()
		case unicode.IsUpper(r):
			// A capital starts a word, unless it continues a run of capitals that is not
			// followed by a lower-case letter ("ID", "MACAddress" → "mac", "address").
			if len(cur) > 0 {
				prevUpper := unicode.IsUpper(rs[i-1])
				nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
				if !prevUpper || nextLower {
					flush()
				}
			}
			cur = append(cur, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// exported turns a name from the documents into an exported Go identifier.
func exported(s string) string {
	var b strings.Builder
	for _, w := range words(s) {
		if v, ok := initialisms[w]; ok {
			b.WriteString(v)
			continue
		}
		rs := []rune(w)
		rs[0] = unicode.ToUpper(rs[0])
		b.WriteString(string(rs))
	}
	id := b.String()
	if id == "" {
		return "X"
	}
	if unicode.IsDigit([]rune(id)[0]) {
		id = "N" + id
	}
	return id
}

// unexported turns a name into an unexported Go identifier that is not a keyword.
func unexported(s string) string {
	id := exported(s)
	ws := words(s)
	if len(ws) > 0 {
		if v, ok := initialisms[ws[0]]; ok && strings.HasPrefix(id, v) {
			id = strings.ToLower(v) + id[len(v):]
		} else {
			rs := []rune(id)
			rs[0] = unicode.ToLower(rs[0])
			id = string(rs)
		}
	}
	if goKeywords[id] || predeclared[id] {
		id += "_"
	}
	return id
}

var goKeywords = map[string]bool{
	"break": true, "case": true, "chan": true, "const": true, "continue": true, "default": true,
	"defer": true, "else": true, "fallthrough": true, "for": true, "func": true, "go": true,
	"goto": true, "if": true, "import": true, "interface": true, "map": true, "package": true,
	"range": true, "return": true, "select": true, "struct": true, "switch": true, "type": true,
	"var": true,
}

var predeclared = map[string]bool{
	"ctx": true, "params": true, "body": true, "req": true, "err": true, "s": true, "string": true,
	"int": true, "bool": true, "error": true, "len": true, "new": true, "url": true, "path": true,
	"query": true, "out": true, "max": true, "min": true, "id_": false,
}

// singular turns an English plural into its singular, for the names of list entries.
func singular(s string) string {
	switch {
	case strings.HasSuffix(s, "ies") && len(s) > 4:
		return s[:len(s)-3] + "y"
	case strings.HasSuffix(s, "sses"), strings.HasSuffix(s, "shes"), strings.HasSuffix(s, "ches"),
		strings.HasSuffix(s, "xes"), strings.HasSuffix(s, "zzes"):
		return s[:len(s)-2]
	case strings.HasSuffix(s, "IDs"):
		return s[:len(s)-1]
	case strings.HasSuffix(s, "ss"), strings.HasSuffix(s, "us"), strings.HasSuffix(s, "is"):
		return s
	case strings.HasSuffix(s, "s") && len(s) > 1:
		return s[:len(s)-1]
	}
	return s
}
