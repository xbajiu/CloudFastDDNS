package assets

import _ "embed"

// DefaultConfig holds the embedded default config.conf template.
//
//go:embed config.conf
var DefaultConfig string

// DefaultIPv4List holds the embedded default Cloudflare IPv4 CIDR ranges.
//
//go:embed cf_ddns/ip.txt
var DefaultIPv4List string

// DefaultIPv6List holds the embedded default Cloudflare IPv6 CIDR ranges.
//
//go:embed cf_ddns/ipv6.txt
var DefaultIPv6List string

// IndexHTML holds the embedded single-page Web console HTML.
//
//go:embed web/static/index.html
var IndexHTML []byte

// LoginHTML holds the embedded standalone Web login page HTML.
//
//go:embed web/static/login.html
var LoginHTML []byte
