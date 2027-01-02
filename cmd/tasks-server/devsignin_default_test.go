//go:build !devsignin

package main

import (
	"flag"
	"testing"
)

// TestNoTestSignInFlag proves that the shipped binary has no flag and no hook
// of the test sign-in.
func TestNoTestSignInFlag(t *testing.T) {
	if devSignIn != nil {
		t.Error("devSignIn is set without the tag devsignin")
	}

	if flag.Lookup("dev-sign-in") != nil {
		t.Error("the flag -dev-sign-in exists without the tag devsignin")
	}
}
