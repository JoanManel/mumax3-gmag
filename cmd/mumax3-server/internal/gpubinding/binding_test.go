package gpubinding

import (
	"reflect"
	"testing"
)

const a = "GPU-11111111-1111-1111-1111-111111111111"
const b = "GPU-22222222-2222-2222-2222-222222222222"
const c = "GPU-33333333-3333-3333-3333-333333333333"

func TestInventoryAndStableSlots(t *testing.T) {
	ids, err := ParseInventory(b+"\r\n"+a+"\r\n")
	if err != nil || !reflect.DeepEqual(ids, []string{b,a}) {
		t.Fatal(ids, err)
	}
	for _, observed := range [][]string{{a,b},{b,a}} {
		got, err := Plan([]string{b,a}, observed, "", false)
		if err != nil || !reflect.DeepEqual(got, []Binding{{b,0},{a,1}}) {
			t.Fatal(got,err)
		}
	}
	for _, value := range []string{a+"\n"+a, "MIG-"+a, "0", "GPU-11111111", a+"\nerror", a+"\n\n"+b} {
		if _, err := ParseInventory(value); err == nil {
			t.Fatal("accepted",value)
		}
	}
}
func TestMasksAndMissingDevices(t *testing.T) {
	for _, tc := range []struct{ config, seen []string; mask string; set, ok bool }{
		{[]string{a},[]string{a,b},"",false,true},
		{[]string{a},[]string{a,b},b+","+a,true,true},
		{[]string{a},[]string{a,b},"",true,false},
		{[]string{a},[]string{a,b},b,true,false},
		{[]string{a},[]string{a,b},"0",true,false},
		{[]string{a},[]string{a,b},a+","+a,true,false},
		{[]string{a},[]string{a,b},a+","+c,true,false},
		{[]string{c},[]string{a,b},"",false,false},
		{[]string{a,a},[]string{a,b},"",false,false},
		{nil,[]string{a,b},"",true,true},
	} {
		got, err := Plan(tc.config,tc.seen,tc.mask,tc.set)
		if (err==nil)!=tc.ok {t.Fatal(tc,got,err)}
	}
}
func TestChildEnvironment(t *testing.T) {
	binding := Binding{a,1}
	parent := []string{"PATH=/fixture","CUDA_VISIBLE_DEVICES="+b+","+a,"OTHER=x"}
	got,err := binding.ChildEnv(parent)
	if err!=nil || !reflect.DeepEqual(got,[]string{"PATH=/fixture","OTHER=x","CUDA_VISIBLE_DEVICES="+a}) {t.Fatal(got,err)}
	if parent[1]!="CUDA_VISIBLE_DEVICES="+b+","+a {t.Fatal("mutated parent")}
	for _, p:=range [][]string{{"CUDA_VISIBLE_DEVICES="+b},{"CUDA_VISIBLE_DEVICES="},{"CUDA_VISIBLE_DEVICES=0"},{"CUDA_VISIBLE_DEVICES="+a,"CUDA_VISIBLE_DEVICES="+a}} {
		if _,err:=binding.ChildEnv(p);err==nil {t.Fatal("expanded or ambiguous mask",p)}
	}
}
