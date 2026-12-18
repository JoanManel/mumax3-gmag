package main

import (
 "bytes"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "os"
 "path/filepath"
 "strconv"
)

// Config keys mirror flags. Explicit CLI values override file settings.
type adminConfig struct {
 Scan *string `json:"scan"`
 Ports *string `json:"ports"`
 Listen *string `json:"listen"`
 Refresh *string `json:"refresh"`
 Discovery *string `json:"discovery"`
 Timeout *string `json:"timeout"`
 ControlPort *int `json:"control_port"`
 ControlCA *string `json:"control_ca"`
 ControlCert *string `json:"control_cert"`
 ControlKey *string `json:"control_key"`
}
func applyConfig(fs *flag.FlagSet,path string) error {
 f,err:=os.Open(path);if err!=nil{return err};defer f.Close()
 const limit=64<<10
 data,err:=io.ReadAll(io.LimitReader(f,limit+1));if err!=nil{return err}
 if len(data)>limit{return fmt.Errorf("configuration too large")}
 // Unmarshal through a strict decoder to reject typos.
 var cfg *adminConfig
 d:=json.NewDecoder(bytes.NewReader(data));d.DisallowUnknownFields()
 if err=d.Decode(&cfg);err!=nil{return err}
 if cfg==nil || d.Decode(new(any))!=io.EOF{return fmt.Errorf("expected a single configuration object")}
 explicit:=map[string]bool{}
 fs.Visit(func(f *flag.Flag){explicit[f.Name]=true})
 values:=map[string]*string{"scan":cfg.Scan,"ports":cfg.Ports,"l":cfg.Listen,"refresh":cfg.Refresh,"discovery":cfg.Discovery,"timeout":cfg.Timeout,"control-ca":cfg.ControlCA,"control-cert":cfg.ControlCert,"control-key":cfg.ControlKey}
 if cfg.ControlPort!=nil {v:=strconv.Itoa(*cfg.ControlPort);values["control-port"]=&v}
 for name,v:=range values {
  if v==nil || explicit[name]{continue}
  value:=*v
  if (name=="control-ca"||name=="control-cert"||name=="control-key") && value!="" && !filepath.IsAbs(value) {
   value=filepath.Join(filepath.Dir(path),value)
  }
  if err:=fs.Set(name,value);err!=nil{return err}
 }
 return nil
}
