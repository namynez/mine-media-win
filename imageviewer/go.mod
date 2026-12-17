module mineimageviewer

go 1.24

require (
	golang.org/x/image v0.24.0
	golang.org/x/text v0.22.0
)

replace golang.org/x/image => ./third_party/ximage

replace golang.org/x/text => ./third_party/xtext
