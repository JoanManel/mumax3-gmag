package main

import (
 "bytes"
 "image"
 _ "image/png"
 "os"
 "path/filepath"
 "testing"

 "github.com/mumax/3/httpfs"
 "github.com/mumax/3/oommf"
)

// Public upstream fixtures; no GPU and no script evaluation. Exercise the
// actual OVF decoder and the image decoder used by ImageShape on transported
// input, not a mock string that merely has an .ovf or .png suffix.
func copyScientificFixtures(t *testing.T,dir string){
 t.Helper()
 for src,dst:=range map[string]string{"testdata/binary4.ovf":"fixture.ovf","frame.png":"fixture.png"}{
  b,e:=os.ReadFile(filepath.Join("..","..","test",filepath.FromSlash(src)));if e!=nil{t.Fatal(e)}
  if e=os.WriteFile(filepath.Join(dir,dst),b,0600);e!=nil{t.Fatal(e)}
 }
}
func checkScientificFormats(t *testing.T,dir string){
 t.Helper()
 for _,name:=range []string{"fixture.ovf","fixture.png"}{
  local,e:=os.ReadFile(filepath.Join(dir,name));if e!=nil{t.Fatal(e)}
  remote,e:=httpfs.Read(name);if e!=nil||!bytes.Equal(local,remote){t.Fatal("transport bytes differ",name,e)}
  if name=="fixture.ovf"{
   field,meta,e:=oommf.Read(bytes.NewReader(remote))
   if e!=nil||field.NComp()!=3||field.Size()!=[3]int{100,25,1}||field.Get(2,99,24,0)!=float64(float32(-2.052794059181906e-07)){t.Fatal("OVF decode",field,meta,e)}
  }else{
   im,_,e:=image.Decode(bytes.NewReader(remote));if e!=nil{t.Fatal("PNG decode",e)}
   bounds:=im.Bounds();w,h:=bounds.Dx(),bounds.Dy()
   if w<=0||h<=0{t.Fatal("empty PNG")}
   inside:=0
   for y:=0;y<16;y++{for x:=0;x<32;x++{
    // Sample cell centers using the upstream ImageShape scaling and Y flip.
    px:=int((float64(x)+0.5)*float64(w)/32)
    py:=h-1-int((float64(y)+0.5)*float64(h)/16)
    r,g,b,a:=im.At(bounds.Min.X+px,bounds.Min.Y+py).RGBA()
    if a>128&&r+g+b<(0xffff*3)/2{inside++}
   }}
   if inside!=134{t.Fatal("fixture mask pixel count",inside)}
  }
 }
}
