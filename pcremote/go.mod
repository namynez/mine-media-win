module minepcremote

go 1.24

require (
	github.com/go-ole/go-ole v1.2.6
	github.com/saltosystems/winrt-go v0.0.0
	github.com/skip2/go-qrcode v0.0.0-00010101000000-000000000000
	tinygo.org/x/bluetooth v0.0.0
)

require golang.org/x/sys v0.23.0 // indirect

replace github.com/skip2/go-qrcode => ./third_party/go-qrcode

replace tinygo.org/x/bluetooth => ./third_party/bluetooth

replace github.com/saltosystems/winrt-go => ./third_party/winrt-go

replace github.com/go-ole/go-ole => ./third_party/go-ole

replace golang.org/x/sys => ./third_party/xsys
