//go:build !windows

package main

func bonjourRegister(ifIndex int, ip []byte, names []string) func() { return func() {} }
