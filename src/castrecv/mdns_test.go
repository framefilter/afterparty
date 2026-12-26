package main

import (
	"errors"
	"slices"
	"testing"
	"time"
)

// Start vor dem WLAN: warten statt enden, nach einem Adresswechsel neu anmelden.
func TestAdvertiseFollowsAddress(t *testing.T) {
	steps := [][]string{nil, nil, {"192.0.2.1"}, {"192.0.2.1"}, {"192.0.2.1"}, {"192.0.2.2"}, nil}
	var got []string
	tries, n := 0, 0
	stop := make(chan struct{})
	advertise(stop, time.Millisecond, func() []string {
		if n == len(steps) {
			close(stop)
			n++
		}
		if n > len(steps) {
			return nil
		}
		n++
		return steps[n-1]
	}, func(ips []string) (func(), error) {
		if tries++; tries == 1 {
			return nil, errors.New("no")
		}
		got = append(got, "+"+ips[0])
		return func() { got = append(got, "-"+ips[0]) }, nil
	})
	if want := []string{"+192.0.2.1", "-192.0.2.1", "+192.0.2.2", "-192.0.2.2"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}
