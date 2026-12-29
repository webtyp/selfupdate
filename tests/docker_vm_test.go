package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"webtyp.com/selfupdate"
	"webtyp.com/vm"
)

// twoMachinesOnABridge stands for a server that already runs a virtual machine on a network bridge: "office" and
// "guest" only reach each other across br0.
const twoMachinesOnABridge = `set -e
ip link add br0 type bridge; ip link set br0 up
for n in office:1 guest:2; do name=${n%%:*}; ip netns add $name
ip link add v-$name type veth peer name eth0 netns $name; ip link set v-$name master br0 up
ip -n $name addr add 10.99.0.${n##*:}/24 dev eth0; ip -n $name link set eth0 up; done; sleep 2`

const officeReachesGuest = "ip netns exec office ping -c1 -W2 10.99.0.2"

// TestInstallPutsDockerWithoutCuttingBridges: `selfupdate install` on a server without Docker installs it, and what
// crosses a bridge never stops.
//
// Run: WEBTYP_VM_TEST=1 go test -v -run TestInstallPutsDockerWithoutCuttingBridges ./...
func TestInstallPutsDockerWithoutCuttingBridges(t *testing.T) {
	ctx, machine := debianWithSelfupdate(t)
	must := func(why, cmd string) string {
		t.Helper()
		out, errOut, err := machine.Exec(ctx, cmd)
		if err != nil {
			t.Fatalf("%s: %v\n%s\n%s", why, err, out, errOut)
		}
		return out
	}

	must("bridge", twoMachinesOnABridge)
	must("office reaches guest before Docker", officeReachesGuest)
	must("continuous ping", "nohup ip netns exec office ping -i 0.2 10.99.0.2 >/tmp/ping.log 2>&1 </dev/null & sleep 1")

	// No token is typed: install stops there, with Docker already in place.
	out, errOut, err := machine.Exec(ctx, selfupdate.BinPath+" install acme/shop </dev/null")
	if err == nil || !strings.Contains(errOut, selfupdate.ErrNoGitHubToken.Error()) {
		t.Fatalf("install without tokens: err=%v\n%s\n%s", err, out, errOut)
	}
	t.Log(errOut)
	must("docker and compose answer", "docker info >/dev/null && docker compose version")
	if out, _, _ := machine.Exec(ctx, "dpkg -s needrestart"); strings.Contains(out, "install ok installed") {
		t.Fatal("needrestart was installed: it restarts other services of the server")
	}
	if rules := must("rules", "iptables -S FORWARD; cat /proc/sys/net/bridge/bridge-nf-call-iptables"); !strings.Contains(rules, "-P FORWARD DROP") {
		t.Fatalf("Docker no longer drops forwarded traffic: this test proves nothing\n%s", rules)
	} else {
		t.Log(rules)
	}
	must("office reaches guest after Docker", officeReachesGuest)
	must("after restarting Docker", "systemctl restart docker && "+officeReachesGuest)
	pings := must("stop ping", "pkill -INT ping; sleep 1; tail -3 /tmp/ping.log")
	t.Log(pings)
	if !strings.Contains(pings, " 0% packet loss") {
		t.Fatalf("the bridge was cut while Docker was installed:\n%s", pings)
	}

	started := must("start time", "systemctl show docker -p ActiveEnterTimestamp")
	_, _, _ = machine.Exec(ctx, selfupdate.BinPath+" install acme/shop </dev/null")
	if again := must("start time", "systemctl show docker -p ActiveEnterTimestamp"); again != started {
		t.Fatalf("a second install restarted Docker: %s → %s", started, again)
	}

	// Control: without the rule the bridge is cut, so the rule is what keeps it open.
	must("remove the rule", "iptables -D FORWARD -m physdev --physdev-is-bridged -j ACCEPT")
	if _, _, err := machine.Exec(ctx, officeReachesGuest); err == nil {
		t.Fatal("the bridge works without the rule: this test proves nothing")
	}
}

// debianWithSelfupdate starts a Debian 13 machine with this tree's selfupdate at BinPath and nothing else.
func debianWithSelfupdate(t *testing.T) (context.Context, *vm.Machine) {
	t.Helper()
	if os.Getenv("WEBTYP_VM_TEST") != "1" {
		t.Skip("set WEBTYP_VM_TEST=1 to run the live Debian 13 KVM test")
	}
	imagePath := os.Getenv("WEBTYP_VM_DEBIAN13")
	if imagePath == "" {
		home, _ := os.UserHomeDir()
		imagePath = filepath.Join(home, "Dev", "VM", "ISOS", vm.Debian13.Filename)
	}
	if _, err := os.Stat(imagePath); err != nil {
		t.Skipf("Debian 13 base image not found at %s", imagePath)
	}
	binPath := filepath.Join(t.TempDir(), "selfupdate")
	build := exec.Command("go", "build", "-o", binPath, "./cmd/selfupdate")
	build.Dir = ".."
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH=amd64")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build selfupdate: %v\n%s", err, out)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	t.Cleanup(cancel)
	machine, err := vm.Start(ctx, vm.Config{
		Name: "debian13-install-test", BaseImage: imagePath, CPUs: 2, MemoryMB: 2048, DiskGB: 15,
		SSHUser: "root", Log: vmTestWriter{t},
	})
	if err != nil {
		t.Fatalf("vm.Start: %v", err)
	}
	t.Cleanup(func() { machine.Close() })
	if err := machine.CopyFile(ctx, binPath, selfupdate.BinPath, 0o755); err != nil {
		t.Fatal(err)
	}
	return ctx, machine
}
