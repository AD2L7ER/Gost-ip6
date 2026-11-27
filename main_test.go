package main

import (
	"archive/tar"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReleaseAssets(t *testing.T) {
	r:=release{Tag:"v3.3.3",Assets:[]asset{
		{Name:"gost_3.3.3_linux_amd64.tar.gz",URL:"https://github.com/go-gost/gost/releases/download/v3.3.3/gost_3.3.3_linux_amd64.tar.gz"},
		{Name:"checksums.txt",URL:"https://github.com/go-gost/gost/releases/download/v3.3.3/checksums.txt"},
	}}
	if _,_,e:=releaseAssets(r,"amd64");e!=nil{t.Fatal(e)}
	if _,_,e:=releaseAssets(r,"arm64");e==nil{t.Fatal("accepted wrong architecture")}
	r.Prerelease=true;if _,_,e:=releaseAssets(r,"amd64");e==nil{t.Fatal("accepted prerelease")}
	r.Prerelease=false;r.Assets[0].URL="https://example.com/bad";if _,_,e:=releaseAssets(r,"amd64");e==nil{t.Fatal("accepted bad URL")}
	r.Tag="v4.0.0";if _,_,e:=releaseAssets(r,"amd64");e==nil{t.Fatal("accepted incompatible major")}
}
func TestChecksum(t *testing.T){
	d:=strings.Repeat("a",64);got,e:=checksum(d+" *archive\n","archive");if e!=nil||got!=d{t.Fatal(got,e)}
	if _,e:=checksum(d+" other","archive");e==nil{t.Fatal("accepted missing checksum")}
	if _,e:=checksum(d+" archive\n"+d+" archive","archive");e==nil{t.Fatal("accepted duplicate checksum")}
}
func TestPorts(t *testing.T){
	for _,tc:=range []struct{s,mode string;want []int}{
		{"443, 8443","manual",[]int{443,8443}},{"54,57","range",[]int{54,55,56,57}},{"443,443","range",[]int{443}},
	}{got,e:=parsePorts(tc.s,tc.mode);if e!=nil||!reflect.DeepEqual(got,tc.want){t.Fatal(tc,got,e)}}
	for _,s:=range []string{"443,443","0","65536","x","1,"}{if _,e:=parsePorts(s,"manual");e==nil{t.Fatal("accepted",s)}}
	if _,e:=parsePorts("99,1","range");e==nil{t.Fatal("accepted descending range")}
}
func TestConfig(t *testing.T){
	for _,tc:=range []struct{s string;f int}{{"192.0.2.1",4},{"2001:db8::1",6}}{if got,e:=parseIP(tc.s,tc.f);e!=nil||got!=tc.s{t.Fatal(got,e)}}
	if _,e:=parseIP("2001:db8::1",4);e==nil{t.Fatal("wrong IP family accepted")}
	for _,p:=range []string{"tcp","udp","grpc"}{
		s:=makeConfig("2001:db8::1",[]int{443},p,"::").Services[0]
		h:=p;if p=="grpc"{h="forward"}
		if s.Addr!="[::]:443"||s.Forwarder.Nodes[0].Addr!="[2001:db8::1]:443"||s.Handler.Type!=h||s.Listener.Type!=p{t.Fatal(s)}
	}
}
func TestExtract(t *testing.T){
	dir:=t.TempDir();archive:=filepath.Join(dir,"test.tar.gz")
	f,e:=os.Create(archive);if e!=nil{t.Fatal(e)};g:=gzip.NewWriter(f);w:=tar.NewWriter(g)
	for _,n:=range []string{"../../outside","gost"}{
		b:=[]byte("hello")
		if e=w.WriteHeader(&tar.Header{Name:n,Mode:0755,Size:int64(len(b)),Typeflag:tar.TypeReg});e!=nil{t.Fatal(e)}
		if _,e=w.Write(b);e!=nil{t.Fatal(e)}
	}
	if e=w.Close();e!=nil{t.Fatal(e)};if e=g.Close();e!=nil{t.Fatal(e)};if e=f.Close();e!=nil{t.Fatal(e)}
	dst:=filepath.Join(dir,"out")
	if e=extract(archive,dst);e!=nil{t.Fatal(e)}
	b,e:=os.ReadFile(dst);if e!=nil||string(b)!="hello"{t.Fatal(string(b),e)}
	if _,e=os.Stat(filepath.Join(dir,"outside"));!os.IsNotExist(e){t.Fatal("unexpected file")}
}
func TestVersion(t *testing.T){
	if !matchesVersion("gost v3.3.3 (go1.25 linux/amd64)","v3.3.3"){t.Fatal("valid version rejected")}
	if matchesVersion("gost v3.3.30","v3.3.3"){t.Fatal("wrong version accepted")}
}
func TestOfficialRelease(t *testing.T){
	if os.Getenv("GOST_INTEGRATION")!="1"{t.Skip("set GOST_INTEGRATION=1 to download official release")}
	arch,e:=architecture();if e!=nil{t.Fatal(e)}
	tag,file,e:=prepareRelease(t.TempDir(),arch);if e!=nil{t.Fatal(e)}
	if !matchesVersion(version(file),tag){t.Fatal(tag,version(file))}
}
