package main

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	managerVersion = "1.0.1"
	base = "/usr/local/lib/gost-ip6"
	binary = base + "/gost"
	manager = base + "/manager"
	legacy = "/usr/local/bin/gost"
	launcher = "/usr/local/bin/gost-ip6"
	conf = "/etc/gost-ip6"
	unitDir = "/etc/systemd/system"
	prefix = "gost-ip6-tunnel-"
	api = "https://api.github.com/repos/go-gost/gost/releases/latest"
	raw = "https://raw.githubusercontent.com/AD2L7ER/Gost-ip6/main/install.sh"
	chunk = 1024
)

var (
	input = bufio.NewReader(os.Stdin)
	stable = regexp.MustCompile("^v3\\.[0-9]+\\.[0-9]+$")
	v3 = regexp.MustCompile("\\bv?3\\.[0-9]+\\.[0-9]+\\b")
	hex64 = regexp.MustCompile("^[a-fA-F0-9]{64}$")
	portPattern = regexp.MustCompile("^[0-9]{1,5}$")
	legacyPattern = regexp.MustCompile("^gost_[A-Za-z0-9_.:@-]+\\.service$")
	bindings = map[string]string{"1":"0.0.0.0","2":"::","3":"127.0.0.1","4":"::1"}
	errEOF = errors.New("input closed")
	client = &http.Client{Timeout: 5 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) >= 10 { return errors.New("unsafe redirect") }
		return nil
	}}
)

const (
	cyan = "\x1b[36m"
	magenta = "\x1b[35m"
	green = "\x1b[32m"
	yellow = "\x1b[33m"
	red = "\x1b[31m"
	white = "\x1b[97m"
	reset = "\x1b[0m"
)

func colored(color, s string) string {
	stat, err := os.Stdout.Stat()
	_, noColor := os.LookupEnv("NO_COLOR")
	if err != nil || stat.Mode()&os.ModeCharDevice == 0 || os.Getenv("TERM") == "dumb" || noColor {
		return s
	}
	return color + s + reset
}

func info(s string) { fmt.Println(colored(green, s)) }
func warn(s string) { fmt.Println(colored(yellow, s)) }
func failure(err error) { fmt.Fprintln(os.Stderr, colored(red, "Error: "+err.Error())) }

func options(title string, items ...string) {
	fmt.Println(colored(green, title))
	for i, item := range items {
		fmt.Printf("%s %s\n", colored(cyan, fmt.Sprintf("%d.", i+1)), item)
	}
}

func choose(title string, items ...string) (string, error) {
	options(title, items...)
	return ask("Your choice: ")
}

func ask(prompt string) (string, error) {
	fmt.Print(colored(white, prompt))
	s, err := input.ReadString('\n')
	if err != nil && len(s) == 0 { return "", errEOF }
	return strings.TrimSpace(s), nil
}
func confirm(prompt string) (bool,error) {
	s, err := ask(prompt + " [y/N]: ")
	return strings.EqualFold(s,"y"), err
}
func run(name string,args ...string) error {
	c:=exec.Command(name,args...)
	c.Stdin=os.Stdin; c.Stdout=os.Stdout; c.Stderr=os.Stderr
	return c.Run()
}
func output(name string,args ...string)(string,error){
	b,err:=exec.Command(name,args...).CombinedOutput()
	if err!=nil {return string(b),fmt.Errorf("%s: %w: %s",name,err,strings.TrimSpace(string(b)))}
	return strings.TrimSpace(string(b)),nil
}
func ctl(args ...string)error{return run("systemctl",args...)}
func active(unit string)bool{return exec.Command("systemctl","is-active","--quiet",unit).Run()==nil}
func regular(p string)bool{st,err:=os.Lstat(p);return err==nil && st.Mode().IsRegular()}
func exists(p string)bool{_,err:=os.Lstat(p);return err==nil}
func mkdir(p string)error{return os.MkdirAll(p,0700)}
func remove(p string)error{err:=os.Remove(p);if os.IsNotExist(err){return nil};return err}

func atomicWrite(dst string,r io.Reader,mode os.FileMode)error{
	if err:=mkdir(filepath.Dir(dst));err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(dst),".gost-ip6-")
	if err!=nil{return err}
	defer os.Remove(f.Name())
	defer f.Close()
	if _,err=io.Copy(f,r);err!=nil{return err}
	if err=f.Chmod(mode);err!=nil{return err}
	if err=f.Sync();err!=nil{return err}
	if err=f.Close();err!=nil{return err}
	return os.Rename(f.Name(),dst)
}
func write(dst,s string,mode os.FileMode)error{return atomicWrite(dst,strings.NewReader(s),mode)}
func copyFile(src,dst string,mode os.FileMode)error{
	f,err:=os.Open(src);if err!=nil{return err};defer f.Close()
	return atomicWrite(dst,f,mode)
}
func fetch(url,dst string,limit int64)error{
	req,err:=http.NewRequest("GET",url,nil);if err!=nil{return err}
	req.Header.Set("User-Agent","gost-ip6-manager")
	resp,err:=client.Do(req);if err!=nil{return err};defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{return fmt.Errorf("download %s: HTTP %d",url,resp.StatusCode)}
	f,err:=os.Create(dst);if err!=nil{return err};defer f.Close()
	n,err:=io.Copy(f,io.LimitReader(resp.Body,limit+1))
	if err!=nil{return err};if n==0||n>limit{return errors.New("invalid download size")}
	return f.Close()
}
type asset struct{
	Name string `json:"name"`
	URL string `json:"browser_download_url"`
	Digest string `json:"digest"`
}
type release struct{
	Tag string `json:"tag_name"`
	Draft bool `json:"draft"`
	Prerelease bool `json:"prerelease"`
	Assets []asset `json:"assets"`
}
func releaseAssets(r release,arch string)(asset,asset,error){
	if r.Draft||r.Prerelease||!stable.MatchString(r.Tag){return asset{},asset{},errors.New("latest release is not stable GOST v3")}
	name:="gost_"+r.Tag[1:]+"_linux_"+arch+".tar.gz"
	root:="https://github.com/go-gost/gost/releases/download/"+r.Tag+"/"
	find:=func(n string)(asset,error){
		var found asset; count:=0
		for _,a:=range r.Assets{if a.Name==n{found=a;count++}}
		if count!=1||found.URL!=root+n{return asset{},fmt.Errorf("missing or unexpected asset: %s",n)}
		return found,nil
	}
	a,err:=find(name);if err!=nil{return asset{},asset{},err}
	b,err:=find("checksums.txt");return a,b,err
}
func checksum(text,name string)(string,error){
	var found string; count:=0
	for _,line:=range strings.Split(text,"\n"){
		f:=strings.Fields(line)
		if len(f)==2&&strings.TrimPrefix(f[1],"*")==name&&hex64.MatchString(f[0]){found=strings.ToLower(f[0]);count++}
	}
	if count!=1{return "",errors.New("missing or ambiguous SHA-256 checksum")}
	return found,nil
}
func digest(file string)(string,error){
	f,err:=os.Open(file);if err!=nil{return "",err};defer f.Close()
	h:=sha256.New();if _,err=io.Copy(h,f);err!=nil{return "",err};return hex.EncodeToString(h.Sum(nil)),nil
}
func verifyAsset(a asset,file string)error{
	if a.Digest==""{return nil}
	d,err:=digest(file);if err!=nil{return err}
	if "sha256:"+d!=a.Digest{return fmt.Errorf("asset digest mismatch: %s",a.Name)}
	return nil
}
func extract(archive,dst string)error{
	f,err:=os.Open(archive);if err!=nil{return err};defer f.Close()
	g,err:=gzip.NewReader(f);if err!=nil{return err};defer g.Close()
	t:=tar.NewReader(g);count:=0
	for{
		h,e:=t.Next();if e==io.EOF{break};if e!=nil{return e}
		if (h.Typeflag==tar.TypeReg||h.Typeflag==tar.TypeRegA)&&path.Base(h.Name)=="gost"{
			count++;if count!=1||h.Size<=0||h.Size>256<<20{return errors.New("invalid archive binary")}
			if err:=atomicWrite(dst,t,0755);err!=nil{return err}
		}
	}
	if count!=1{return errors.New("archive has no regular gost executable")};return nil
}
func architecture()(string,error){
	switch runtime.GOARCH{
	case "amd64","arm64","386","riscv64","s390x","loong64":return runtime.GOARCH,nil
	case "arm":
		s,err:=output("uname","-m");if err!=nil{return "",err}
		switch s{case "armv7l":return "armv7",nil;case "armv6l":return "armv6",nil;case "armv5tel":return "armv5",nil}
	}
	return "",fmt.Errorf("unsupported GOST architecture: %s",runtime.GOARCH)
}
func version(file string)string{
	if !regular(file){return "not installed"}
	v,err:=output(file,"-V");if err!=nil{return "version unavailable"};return v
}
func matchesVersion(s,tag string)bool{
	for _,f:=range strings.Fields(s){
		if strings.Trim(f,"(),")==tag||strings.Trim(f,"(),")==strings.TrimPrefix(tag,"v"){return true}
	}
	return false
}
func prepareRelease(dir,arch string)(string,string,error){
	if err:=fetch(api,filepath.Join(dir,"release.json"),4<<20);err!=nil{return "","",err}
	b,err:=os.ReadFile(filepath.Join(dir,"release.json"));if err!=nil{return "","",err}
	var r release;if err=json.Unmarshal(b,&r);err!=nil{return "","",err}
	a,c,err:=releaseAssets(r,arch);if err!=nil{return "","",err}
	info("Downloading GOST "+r.Tag+" for "+arch+"...")
	for _,x:=range []asset{a,c}{
		p:=filepath.Join(dir,x.Name)
		if err=fetch(x.URL,p,256<<20);err!=nil{return "","",err}
		if err=verifyAsset(x,p);err!=nil{return "","",err}
	}
	info("Verifying SHA-256 checksum...")
	b,err=os.ReadFile(filepath.Join(dir,c.Name));if err!=nil{return "","",err}
	want,err:=checksum(string(b),a.Name);if err!=nil{return "","",err}
	got,err:=digest(filepath.Join(dir,a.Name));if err!=nil{return "","",err}
	if want!=got{return "","",errors.New("archive SHA-256 mismatch")}
	candidate:=filepath.Join(dir,"gost")
	if err=extract(filepath.Join(dir,a.Name),candidate);err!=nil{return "","",err}
	if !matchesVersion(version(candidate),r.Tag){return "","",errors.New("executable reports unexpected version")}
	return r.Tag,candidate,nil
}
func managedUnits()[]string{
	files,_:=filepath.Glob(filepath.Join(unitDir,prefix+"*.service"))
	var names []string;for _,f:=range files{if regular(f){names=append(names,filepath.Base(f))}};return names
}
func legacyUnits()[]string{
	s,err:=output("systemctl","list-unit-files","gost_*.service","--no-legend","--no-pager")
	if err!=nil{return nil}
	var names []string
	for _,line:=range strings.Split(s,"\n"){
		f:=strings.Fields(line);if len(f)==0||!legacyPattern.MatchString(f[0]){continue}
		v,e:=output("systemctl","show","-p","ExecStart","--value",f[0])
		if e==nil&&strings.Contains(v,"path=/usr/local/bin/gost "){names=append(names,f[0])}
	};return names
}
func activeUnits(units []string)[]string{var names []string;for _,u:=range units{if active(u){names=append(names,u)}};return names}
func requireActive(units []string)error{
	time.Sleep(2*time.Second)
	for _,u:=range units{if !active(u){return fmt.Errorf("service not active: %s",u)}};return nil
}
func restart(units []string)error{
	if len(units)==0{return nil}
	if err:=ctl(append([]string{"restart"},units...)...);err!=nil{return err};return requireActive(units)
}
func installLatest(target string,units []string)error{
	if exists(target)&&!regular(target){return errors.New("refusing to replace non-regular executable")}
	arch,err:=architecture();if err!=nil{return err}
	dir,err:=os.MkdirTemp(base,"release-");if err!=nil{return err};defer os.RemoveAll(dir)
	info("Checking official stable GOST release...")
	tag,candidate,err:=prepareRelease(dir,arch);if err!=nil{return err}
	if matchesVersion(version(target),tag){fmt.Println(tag,"already installed");return nil}
	hadOld:=regular(target)
	backup:=base+"/gost.previous";if target==legacy{backup=base+"/legacy-gost.previous"}
	if hadOld{if err=copyFile(target,backup,0755);err!=nil{return err}}
	live:=activeUnits(units)
	if err=copyFile(candidate,target,0755);err!=nil{return err}
	if err=restart(live);err!=nil{
		if hadOld{
			if e:=copyFile(backup,target,0755);e!=nil{return fmt.Errorf("update failed: %v; rollback failed: %w",err,e)}
			if e:=restart(live);e!=nil{return fmt.Errorf("update failed: %v; rollback restart failed: %w",err,e)}
		}else if e:=remove(target);e!=nil{return fmt.Errorf("update failed: %v; cleanup failed: %w",err,e)}
		return fmt.Errorf("update failed; restored previous state: %w",err)
	}
	info(fmt.Sprintf("GOST %s installed at %s; SHA-256 verified.",tag,target))
	return nil
}
func parsePorts(text,mode string)([]int,error){
	var ports []int;seen:=map[int]bool{}
	for _,s:=range strings.Split(text,","){
		s=strings.TrimSpace(s);if !portPattern.MatchString(s){return nil,errors.New("enter numeric comma-separated ports")}
		n,_:=strconv.Atoi(s);if n<1||n>65535{return nil,errors.New("port outside 1-65535")}
		if mode=="manual"&&seen[n]{return nil,errors.New("duplicate port")};seen[n]=true;ports=append(ports,n)
	}
	if mode=="range"{
		if len(ports)!=2||ports[0]>ports[1]{return nil,errors.New("range must be start,end in ascending order")}
		var r []int;for n:=ports[0];n<=ports[1];n++{r=append(r,n)};return r,nil
	}
	if mode!="manual"{return nil,errors.New("invalid port mode")};return ports,nil
}
func parseIP(s string,family int)(string,error){
	ip:=net.ParseIP(s)
	if ip==nil||ip.IsUnspecified()||ip.IsMulticast()||(family==4&&ip.To4()==nil)||(family==6&&(ip.To4()!=nil||!strings.Contains(s,":")))||(family==4&&strings.Contains(s,":")){return "",errors.New("invalid destination IP for selected family")}
	return ip.String(),nil
}
type kind struct{Type string `json:"type"`}
type node struct{Name string `json:"name"`;Addr string `json:"addr"`}
type forwarder struct{Nodes []node `json:"nodes"`}
type service struct{
	Name string `json:"name"`
	Addr string `json:"addr"`
	Handler kind `json:"handler"`
	Listener kind `json:"listener"`
	Forwarder forwarder `json:"forwarder"`
}
type config struct{Services []service `json:"services"`;Log map[string]string `json:"log"`}
func makeConfig(dest string,ports []int,proto,bind string)config{
	c:=config{Log:map[string]string{"level":"error"}}
	handler:=proto;if proto=="grpc"{handler="forward"}
	for _,p:=range ports{
		s:=strconv.Itoa(p)
		c.Services=append(c.Services,service{Name:proto+"-"+s,Addr:net.JoinHostPort(bind,s),
			Handler:kind{handler},Listener:kind{proto},Forwarder:forwarder{[]node{{"destination",net.JoinHostPort(dest,s)}}}})
	};return c
}
func readConfig(file string)(config,error){
	var c config;b,err:=os.ReadFile(file);if err!=nil{return c,err};err=json.Unmarshal(b,&c);return c,err
}
func transport(p string)string{if p=="udp"{return p};return "tcp"}
func checkPorts(ports []int,proto,bind string)error{
	wanted:=map[int]bool{};for _,p:=range ports{wanted[p]=true}
	files,err:=filepath.Glob(filepath.Join(conf,prefix+"*.json"));if err!=nil{return err}
	for _,f:=range files{
		c,e:=readConfig(f);if e!=nil{return e}
		for _,s:=range c.Services{
			_,p,e:=net.SplitHostPort(s.Addr);if e!=nil{return e}
			n,e:=strconv.Atoi(p);if e!=nil{return e}
			if wanted[n]&&transport(proto)==transport(s.Listener.Type){return fmt.Errorf("port %d already managed in %s",n,f)}
		}
	}
	for _,p:=range ports{
		addr:=net.JoinHostPort(bind,strconv.Itoa(p))
		if proto=="udp"{l,e:=net.ListenPacket("udp",addr);if e!=nil{return e};l.Close()}else{l,e:=net.Listen("tcp",addr);if e!=nil{return e};l.Close()}
	};return nil
}
func serviceText(name string)string{
	return fmt.Sprintf("[Unit]\nDescription=GOST forwarding %s\nWants=network-online.target\nAfter=network-online.target\n\n[Service]\nType=simple\nExecStart=%s -C %s/%s.json\nRestart=on-failure\nRestartSec=3s\nLimitNOFILE=1048576\nNoNewPrivileges=true\n\n[Install]\nWantedBy=multi-user.target\n",name,binary,conf,name)
}
func cleanupUnits(names []string){
	for _,n:=range names{_ = ctl("disable","--now",n+".service");_ = remove(filepath.Join(unitDir,n+".service"));_ = remove(filepath.Join(conf,n+".json"))}
	_ = ctl("daemon-reload")
}
func addTunnel(family int)error{
	if family==0{s,e:=ask("Destination IP family (4/6): ");if e!=nil{return e};if s=="4"{family=4}else if s=="6"{family=6}else{return errors.New("invalid family")}}
	s,e:=ask(fmt.Sprintf("Please enter the destination IPv%d: ",family));if e!=nil{return e};dest,e:=parseIP(s,family);if e!=nil{return e}
	s,e=choose("Please choose a port entry mode:", "Enter manually (comma-separated ports)", "Enter a port range");if e!=nil{return e};mode:=map[string]string{"1":"manual","2":"range"}[s];if mode==""{return errors.New("invalid port mode")}
	prompt:="Please enter the desired ports (e.g. 443,8443): ";if mode=="range"{prompt="Please enter the port range (e.g. 54,65000): "};s,e=ask(prompt);if e!=nil{return e};ports,e:=parsePorts(s,mode);if e!=nil{return e}
	s,e=choose("Select the protocol:", "By TCP Protocol", "By UDP Protocol", "By gRPC Protocol");if e!=nil{return e};proto:=map[string]string{"1":"tcp","2":"udp","3":"grpc"}[s];if proto==""{return errors.New("invalid protocol")}
	options("Select the listening address:", "IPv4 wildcard (default)", "IPv6 wildcard (may also accept IPv4)", "Local IPv4 only", "Local IPv6 only")
	s,e=ask("Listen address [1]: ");if e!=nil{return e};if s==""{s="1"};bind:=bindings[s];if bind==""{return errors.New("invalid bind address")}
	fmt.Println(colored(green, "Selected configuration:"));fmt.Printf("Destination IP: %s\nPorts: %d (%d ... %d)\nProtocol: %s\nListen IP: %s\n", dest,len(ports),ports[0],ports[len(ports)-1],proto,bind)
	if s=="1"||s=="2"{warn("Warning: listeners may be public. Restrict access with your firewall.")}
	if proto=="grpc"{warn("gRPC requires a compatible GOST client; upstream experimental transport.")}
	ok,e:=confirm("Apply configuration?");if e!=nil||!ok{return e}
	info("Checking ports...");if e=checkPorts(ports,proto,bind);e!=nil{return e}
	if !regular(binary){if e=installLatest(binary,nil);e!=nil{return e}}
	id:=make([]byte,8);if _,e=rand.Read(id);e!=nil{return e}
	var names,units []string;success:=false
	defer func(){if !success{cleanupUnits(names)}}()
	for i:=0;i<len(ports);i+=chunk{
		end:=i+chunk;if end>len(ports){end=len(ports)}
		n:=fmt.Sprintf("%s%s-%03d",prefix,hex.EncodeToString(id),i/chunk)
		names=append(names,n);units=append(units,n+".service")
		b,e:=json.MarshalIndent(makeConfig(dest,ports[i:end],proto,bind),"","  ");if e!=nil{return e}
		if e=write(filepath.Join(conf,n+".json"),string(b)+"\n",0600);e!=nil{return e}
		if e=write(filepath.Join(unitDir,n+".service"),serviceText(n),0644);e!=nil{return e}
	}
	info("Starting systemd services...");if e=ctl("daemon-reload");e!=nil{return e}
	if e=ctl(append([]string{"enable","--now"},units...)...);e!=nil{return e}
	if e=requireActive(units);e!=nil{return e}
	success=true;info("GOST configuration applied successfully. Enabled at boot.");return nil
}
func status()error{
	info("Managed GOST: "+version(binary))
	for _,u:=range managedUnits(){
		c,e:=readConfig(filepath.Join(conf,strings.TrimSuffix(u,".service")+".json"))
		if e!=nil||len(c.Services)==0||len(c.Services[0].Forwarder.Nodes)==0{fmt.Println(u,"configuration unavailable");continue}
		f:=c.Services[0];state:=colored(red,"inactive");if active(u){state=colored(green,"active")}
		fmt.Printf("%s: %s; %d %s ports; %s -> %s; last %s\n",u,state,len(c.Services),f.Listener.Type,f.Addr,f.Forwarder.Nodes[0].Addr,c.Services[len(c.Services)-1].Addr)
	}
	if regular(legacy){fmt.Println("Legacy GOST:",version(legacy));for _,u:=range legacyUnits(){fmt.Printf("%s: active=%t (legacy)\n",u,active(u))}}
	return nil
}
func updateManager()error{
	ok,e:=confirm("Update manager from AD2L7ER/Gost-ip6?");if e!=nil||!ok{return e}
	d,e:=os.MkdirTemp(base,"manager-update-");if e!=nil{return e};defer os.RemoveAll(d)
	f:=filepath.Join(d,"install.sh");if e=fetch(raw,f,1<<20);e!=nil{return e}
	if e=run("bash",f,"--update","--install-only");e!=nil{return e}
	fmt.Println("Manager updated; exit and run gost-ip6 again.");return nil
}
func updateVersion()error{
	options("Choose GOST version action:", "Install/update latest stable GOST v3", "Upgrade existing legacy GOST v3")
	s,e:=ask("Choice [1]: ");if e!=nil{return e}
	switch s{
	case "", "1":
		ok,e:=confirm("Install latest stable and restart active managed tunnels?");if e!=nil||!ok{return e};return installLatest(binary,managedUnits())
	case "2":
		if !regular(legacy)||!v3.MatchString(version(legacy)){return errors.New("regular legacy GOST v3 required; v2 migration is not automatic")}
		units:=legacyUnits();if len(units)==0{return errors.New("no matching legacy units found")}
		fmt.Println("Legacy units:",strings.Join(units,", "))
		ok,e:=confirm("Back up and upgrade legacy binary, restarting active listed units?");if e!=nil||!ok{return e};return installLatest(legacy,units)
	default:return errors.New("invalid choice")
	}
}
func schedule(task string)error{
	name:="gost-ip6-"+task;u:=name+".service";t:=name+".timer"
	s,e:=choose("Choose maintenance action:", "Enable", "Disable");if e!=nil{return e}
	if s=="2"{
		if exists(filepath.Join(unitDir,t)){if e=ctl("disable","--now",t);e!=nil{return e}}
		if e=remove(filepath.Join(unitDir,t));e!=nil{return e};if e=remove(filepath.Join(unitDir,u));e!=nil{return e};return ctl("daemon-reload")
	}
	if s!="1"{return errors.New("invalid choice")}
	suffix:="h";command:=launcher+" --restart-active"
	if task=="cache"{
		fmt.Println("Dropping page caches affects the whole system and may reduce performance.")
		ok,e:=confirm("Enable anyway?");if e!=nil||!ok{return e}
		suffix="d";command="/bin/sh -c 'sync && echo 3 > /proc/sys/vm/drop_caches'"
	}
	s,e=ask("Interval in "+map[string]string{"h":"hours","d":"days"}[suffix]+" (1-365): ");if e!=nil{return e}
	n,e:=strconv.Atoi(s);if e!=nil||n<1||n>365{return errors.New("invalid interval")}
	if e=write(filepath.Join(unitDir,u),"[Unit]\nDescription=GOST "+task+" maintenance\n[Service]\nType=oneshot\nExecStart="+command+"\n",0644);e!=nil{return e}
	timer:=fmt.Sprintf("[Unit]\nDescription=Scheduled GOST %s\n[Timer]\nOnActiveSec=%d%s\nOnUnitActiveSec=%d%s\nUnit=%s\n[Install]\nWantedBy=timers.target\n",task,n,suffix,n,suffix,u)
	if e=write(filepath.Join(unitDir,t),timer,0644);e!=nil{return e};if e=ctl("daemon-reload");e!=nil{return e}
	if e=ctl("enable","--now",t);e!=nil{return e};return ctl("restart",t)
}
func bbr()error{
	ok,e:=confirm("Enable system-wide BBR and fq queue discipline?");if e!=nil||!ok{return e}
	_ = exec.Command("modprobe","tcp_bbr").Run()
	s,e:=output("sysctl","-n","net.ipv4.tcp_available_congestion_control");if e!=nil{return e}
	found:=false;for _,v:=range strings.Fields(s){if v=="bbr"{found=true}}
	if !found{return errors.New("kernel does not support BBR")}
	if e=run("sysctl","-w","net.core.default_qdisc=fq","net.ipv4.tcp_congestion_control=bbr");e!=nil{return e}
	fmt.Println("BBR enabled; restore previous settings manually to revert.")
	return write("/etc/sysctl.d/90-gost-ip6-bbr.conf","net.core.default_qdisc=fq\nnet.ipv4.tcp_congestion_control=bbr\n",0644)
}
func uninstall()(bool,error){
	ok,e:=confirm("Remove ONLY this manager, its own tunnels, backups and timers?");if e!=nil||!ok{return false,e}
	for _,task:=range []string{"restart","cache"}{
		n:="gost-ip6-"+task
		if exists(filepath.Join(unitDir,n+".timer")){if e=ctl("disable","--now",n+".timer");e!=nil{return false,e}}
		if exists(filepath.Join(unitDir,n+".service")){if e=ctl("stop",n+".service");e!=nil{return false,e}}
		for _,ext:=range []string{".timer",".service"}{if e=remove(filepath.Join(unitDir,n+ext));e!=nil{return false,e}}
	}
	for _,u:=range managedUnits(){if e=ctl("disable","--now",u);e!=nil{return false,e};if e=remove(filepath.Join(unitDir,u));e!=nil{return false,e}}
	files,_:=filepath.Glob(filepath.Join(conf,prefix+"*.json"));for _,f:=range files{if e=remove(f);e!=nil{return false,e}}
	_ = os.Remove(conf)
	if link,e:=os.Readlink(launcher);e==nil&&link==manager{if e=remove(launcher);e!=nil{return false,e}}
	if e=os.RemoveAll(base);e!=nil{return false,e};if e=ctl("daemon-reload");e!=nil{return false,e}
	fmt.Println("Manager removed. Legacy GOST and system-wide BBR settings unchanged.");return true,nil
}
var menuItems = []string{
	"Gost Tunnel By IP4",
	"Gost Tunnel By IP6",
	"Gost Status",
	"Update Script",
	"Add New IP",
	"Change Gost Version",
	"Auto Restart Gost",
	"Auto Clear Cache",
	"Install BBR",
	"Uninstall",
	"Exit",
}

const banner = `  ___|              |        _ _|  _ \   /
 |      _ \    __|  __|        |  |   |  _ \
 |   | (   | \__ \  |          |  ___/  (   |
\____|\___/  ____/ \__|      ___|_|    \___/
`

func showMenu() {
	fmt.Println(colored(magenta, banner))
	fmt.Println(colored(cyan, "AD2L7ER / Gost-ip6"))
	fmt.Println(colored(magenta, "Gost Ip6 Script v"+managerVersion))
	options("Please Choose Your Options:", menuItems...)
}
func withLock(fn func()error)error{
	f,e:=os.OpenFile("/run/lock/gost-ip6.lock",os.O_CREATE|os.O_RDWR,0600);if e!=nil{return e};defer f.Close()
	if e=syscall.Flock(int(f.Fd()),syscall.LOCK_EX|syscall.LOCK_NB);e!=nil{return errors.New("another GOST manager operation is in progress")}
	defer syscall.Flock(int(f.Fd()),syscall.LOCK_UN)
	return fn()
}
func main(){
	if len(os.Args)>1&&os.Args[1]=="--version"{fmt.Println("gost-ip6 "+managerVersion);return}
	if len(os.Args)>1&&os.Args[1]=="--help"{showMenu();return}
	if os.Geteuid()!=0||!exists("/run/systemd/system"){fmt.Fprintln(os.Stderr,"Run as root on Linux with systemd");os.Exit(1)}
	syscall.Umask(0077)
	for _,p:=range []string{base,conf}{if e:=mkdir(p);e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)}}
	if len(os.Args)>1{
		if os.Args[1]!="--restart-active"{fmt.Fprintln(os.Stderr,"Unknown option");os.Exit(1)}
		if e:=withLock(func()error{return restart(activeUnits(managedUnits()))});e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(1)};return
	}
	actions:=map[string]func()error{"1":func()error{return addTunnel(4)},"2":func()error{return addTunnel(6)},"3":status,"4":updateManager,"5":func()error{return addTunnel(0)},"6":updateVersion,"7":func()error{return schedule("restart")},"8":func()error{return schedule("cache")},"9":bbr}
	for{
		showMenu();s,e:=ask("Your choice: ");if e!=nil||s=="11"{return}
		if s=="10"{
			done:=false;e=withLock(func()error{var err error;done,err=uninstall();return err})
			if done{return}
		}else if fn,ok:=actions[s];ok{e=withLock(fn)}else{warn("Invalid choice.");continue}
		if e==errEOF{return};if e!=nil{failure(e)}
	}
}
