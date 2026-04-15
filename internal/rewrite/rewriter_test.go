package rewrite

import (
	"strings"
	"testing"
)

func TestRewriteRequireEnforce(t *testing.T) {
	src := `package test

import "github.com/apg/rogare"

func Withdraw(amount int) {
	rogare.Require(amount > 0)
}
`
	out, err := RewriteSource([]byte(src), TargetDevelopment)
	if err != nil {
		t.Fatal(err)
	}

	result := string(out)
	if !strings.Contains(result, "panic") {
		t.Error("expected panic in rewritten source for Require enforcement")
	}
	if strings.Contains(result, "rogare.Require") {
		t.Error("expected rogare.Require to be rewritten, but it's still present")
	}
}

func TestRewriteRequireStrip(t *testing.T) {
	src := `package test

import "github.com/apg/rogare"

func Withdraw(amount int) {
	rogare.Require(amount > 0)
}
`
	out, err := RewriteSource([]byte(src), TargetProduction)
	if err != nil {
		t.Fatal(err)
	}

	result := string(out)
	if strings.Contains(result, "rogare.Require") {
		t.Error("expected rogare.Require to be stripped in production")
	}
	if strings.Contains(result, "panic") {
		t.Error("expected no panic in production build")
	}
}

func TestRewriteCriticalNotStripped(t *testing.T) {
	src := `package test

import "github.com/apg/rogare"

func Withdraw(amount int) {
	rogare.CriticalRequire(amount > 0)
}
`
	out, err := RewriteSource([]byte(src), TargetProduction)
	if err != nil {
		t.Fatal(err)
	}

	result := string(out)
	if !strings.Contains(result, "panic") {
		t.Error("expected CriticalRequire to remain enforced in production")
	}
}

func TestRewriteNamed(t *testing.T) {
	src := `package test

import "github.com/apg/rogare"

func Withdraw(amount int) {
	rogare.Require(amount > 0, "amount.positive")
}
`
	out, err := RewriteSource([]byte(src), TargetDevelopment)
	if err != nil {
		t.Fatal(err)
	}

	result := string(out)
	if !strings.Contains(result, "amount.positive") {
		t.Error("expected contract name in panic message")
	}
}
