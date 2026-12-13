//go:build !linux && !windows

package simprocess

func ObserveRetainedContainment(root,op string,expected ContainmentIdentity)string{return "unsupported_platform"}
