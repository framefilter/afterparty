module castrecv

go 1.26.0

toolchain go1.26.12

require (
	github.com/grandcat/zeroconf v1.0.0
	afterparty/lfbus v0.0.0
	afterparty/mediaurl v0.0.0
)

require (
	github.com/cenkalti/backoff v2.2.1+incompatible // indirect
	github.com/miekg/dns v1.1.73 // indirect
	golang.org/x/net v0.59.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
)

replace afterparty/lfbus => ../lfbus

replace afterparty/mediaurl => ../mediaurl
