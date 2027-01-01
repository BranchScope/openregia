//go:build !windows

package main

// Here the file is only readable by its owner, and that is all there is without asking for a password at every start.
func seal(b []byte) ([]byte, error)   { return b, nil }
func unseal(b []byte) ([]byte, error) { return b, nil }
