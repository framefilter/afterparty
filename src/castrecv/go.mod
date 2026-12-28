module castrecv

go 1.26.0

toolchain go1.26.12

require (
	afterparty/lfbus v0.0.0
	afterparty/mediaurl v0.0.0
	github.com/grandcat/zeroconf v1.0.0
)

require (
	github.com/cenkalti/backoff v2.2.1+incompatible // indirect
	github.com/miekg/dns v1.1.74 // indirect
	golang.org/x/net v0.63.0 // indirect
	golang.org/x/sys v0.50.0 // indirect
)

replace afterparty/lfbus => ../lfbus

replace afterparty/mediaurl => ../mediaurl
