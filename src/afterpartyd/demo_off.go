//go:build !demo

package main

// Der Demo-Modus (für Screenshots und die Tests der Weboberfläche) ist im normalen Build nicht enthalten.
const demoMode = false

func demoRequested() bool { return false }
func runDemo(string)      {}
