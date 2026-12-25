module tubedeck

go 1.24

require github.com/skip2/go-qrcode v0.0.0-00010101000000-000000000000

replace github.com/skip2/go-qrcode => ./third_party/go-qrcode

require github.com/wailsapp/go-webview2 v1.0.23

require (
	github.com/jchv/go-winloader v0.0.0-20210711035445-715c2860da7e // indirect
	golang.org/x/sys v0.27.0 // indirect
)

replace github.com/wailsapp/go-webview2 => ./third_party/go-webview2

replace github.com/jchv/go-winloader => ./third_party/go-winloader

replace golang.org/x/sys => ./third_party/x-sys
