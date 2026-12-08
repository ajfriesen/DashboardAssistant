module dashboard-assistant-api

go 1.25.0

require (
	github.com/godbus/dbus/v5 v5.2.2
	github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e
	gopkg.in/yaml.v3 v3.0.1
)

require github.com/cloudflare/circl v1.6.5

require (
	dashboard-assistant-licensed v0.0.0
	golang.org/x/sys v0.47.0 // indirect
)

replace dashboard-assistant-licensed => ../licensed
