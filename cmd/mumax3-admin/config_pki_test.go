package main

import (
 "bytes"
 "crypto/tls"
 "crypto/x509"
 "flag"
 "io"
 "os"
 "path/filepath"
 "strings"
 "testing"
)
func TestConfigPrecedence(t *testing.T) {
 dir:=t.TempDir();path:=filepath.Join(dir,"admin.json")
 if e:=os.WriteFile(path,[]byte(`{"scan":"192.0.2.1-20","ports":"35360","control_ca":"ca.pem","control_port":35363}`),0600);e!=nil{t.Fatal(e)}
 fs:=flag.NewFlagSet("test",flag.ContinueOnError)
 scan:=fs.String("scan","","");ports:=fs.String("ports","35361","");ca:=fs.String("control-ca","","");p:=fs.Int("control-port",0,"")
 if e:=fs.Parse([]string{"-ports=35362"});e!=nil{t.Fatal(e)}
 if e:=applyConfig(fs,path);e!=nil{t.Fatal(e)}
 if *scan!="192.0.2.1-20" || *ports!="35362" || *ca!=filepath.Join(dir,"ca.pem") || *p!=35363{t.Fatal(*scan,*ports,*ca,*p)}
 if e:=os.WriteFile(path,[]byte(`{"unknown":true}`),0600);e!=nil{t.Fatal(e)}
 if applyConfig(fs,path)==nil{t.Fatal("unknown key accepted")}
}
func TestPKI(t *testing.T) {
 root:=t.TempDir();ca:=filepath.Join(root,"ca");admin:=filepath.Join(root,"admin");node:=filepath.Join(root,"node")
 if e:=runPKI([]string{"init","-dir",ca},io.Discard);e!=nil{t.Fatal(e)}
 if e:=runPKI([]string{"init","-dir",ca},io.Discard);e==nil{t.Fatal("CA overwritten")}
 var output bytes.Buffer
 if e:=runPKI([]string{"issue","-ca-dir",ca,"-out",admin,"-role","admin"},&output);e!=nil{t.Fatal(e)}
 if !strings.Contains(output.String(),"SHA256 fingerprint:"){t.Fatal(output.String())}
 if e:=runPKI([]string{"issue","-ca-dir",ca,"-out",node,"-role","node","-ip","192.0.2.10"},io.Discard);e!=nil{t.Fatal(e)}
 caPEM,e:=os.ReadFile(filepath.Join(ca,"ca.pem"));if e!=nil{t.Fatal(e)}
 roots:=x509.NewCertPool();if !roots.AppendCertsFromPEM(caPEM){t.Fatal("invalid CA")}
 verify:=func(dir,role,ip string,usage x509.ExtKeyUsage)error {
  pair,e:=tls.LoadX509KeyPair(filepath.Join(dir,role+".pem"),filepath.Join(dir,role+".key"));if e!=nil{return e}
  c,e:=x509.ParseCertificate(pair.Certificate[0]);if e!=nil{return e}
  _,e=c.Verify(x509.VerifyOptions{Roots:roots,DNSName:ip,KeyUsages:[]x509.ExtKeyUsage{usage}});return e
 }
 if e=verify(node,"node","192.0.2.10",x509.ExtKeyUsageServerAuth);e!=nil{t.Fatal(e)}
 if e=verify(node,"node","192.0.2.11",x509.ExtKeyUsageServerAuth);e==nil{t.Fatal("wrong IP accepted")}
 if e=verify(admin,"admin","",x509.ExtKeyUsageClientAuth);e!=nil{t.Fatal(e)}
 if e=verify(admin,"admin","",x509.ExtKeyUsageServerAuth);e==nil{t.Fatal("wrong purpose accepted")}
 for _,dir:=range []string{admin,node}{if _,e=os.Stat(filepath.Join(dir,"ca.key"));!os.IsNotExist(e){t.Fatal("CA key copied")}}
 if e:=runPKI([]string{"issue","-ca-dir",ca,"-out",admin,"-role","admin"},io.Discard);e==nil{t.Fatal("certificate overwritten")}
}
