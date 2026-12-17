//go:build !windows

package main

// runningAsPackage is Windows-only (MSIX).
func runningAsPackage() bool { return false }

func packageFamilyName() string { return "" }
