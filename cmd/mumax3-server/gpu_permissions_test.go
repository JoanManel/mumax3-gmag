package main
import (
	"testing"
	"reflect"
)
func TestPermissionVeto(t *testing.T){
	var p permissionTable
	p.init(2,false)
	if p.begin(0){t.Fatal("default deny")}
	p.set(0,true)
	if !p.begin(0){t.Fatal("admission")}
	p.set(0,false)
	if !p.snapshot()[0].Busy || p.begin(0){t.Fatal("veto interrupted or admitted")}
	p.set(1,true)
	if !p.begin(1){t.Fatal("independent GPU")}
	p.finish(0)
	if p.snapshot()[0].Busy || p.begin(0){t.Fatal("disabled after completion")}
	p.set(0,true)
	if !p.begin(0){t.Fatal("reenable")}
}
func TestSingleGPUEnv(t *testing.T){
	got:=singleGPUEnv([]string{"PATH=x","CUDA_VISIBLE_DEVICES=0,1","cuda_visible_devices=2"},"GPU-test")
	if !reflect.DeepEqual(got,[]string{"PATH=x","CUDA_VISIBLE_DEVICES=GPU-test"}){t.Fatal(got)}
}
