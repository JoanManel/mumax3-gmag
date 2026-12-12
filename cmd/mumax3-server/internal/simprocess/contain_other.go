//go:build !linux && !windows

package simprocess

import "errors"

func newAuthority(root,op string)(authority,error){return nil,errors.New("unsupported process containment platform")}
