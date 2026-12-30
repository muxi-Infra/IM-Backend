package configs

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/vo"
)

func TestNacosConfigCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("username: test-user\npassword: test-secret\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := NewNacosConfig(path)
	if cfg.Username != "test-user" || cfg.Password != "test-secret" {
		t.Fatal("optional Nacos credentials were not loaded")
	}
}

type configUpdateNotifyer chan string

func (n configUpdateNotifyer) Callback(ac AppConf) {
	select {
	case n <- ac.Cache.Addr:
	default:
	}
}

// Use a disposable local Nacos server; never run the integration test against
// a live deployment. The unique test dataId is removed on completion.
func TestNacosClientIntegration(t *testing.T) {
	addr := os.Getenv("NACOS_TEST_ADDR")
	if addr == "" {
		t.Skip("set NACOS_TEST_ADDR and NACOS_TEST_{NAMESPACE,USERNAME,PASSWORD} for local integration")
	}
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		t.Fatal("NACOS_TEST_ADDR must be a numeric loopback address")
	}
	port, err := strconv.ParseUint(portText, 10, 16)
	if err != nil || port == 0 {
		t.Fatal("invalid local port")
	}
	nc := NacosConfig{
		IpAddr: host, Port: port,
		Namespaceid: os.Getenv("NACOS_TEST_NAMESPACE"),
		Username:    os.Getenv("NACOS_TEST_USERNAME"),
		Password:    os.Getenv("NACOS_TEST_PASSWORD"),
		Group:       "im-backend-sdk-test",
		DataId:      fmt.Sprintf("migration-%d.yaml", time.Now().UnixNano()),
	}
	if nc.Namespaceid == "" || nc.Username == "" || nc.Password == "" {
		t.Fatal("test namespace and credentials are required")
	}
	client := NewNacosClient(nc)
	defer client.client.CloseClient()

	param := vo.ConfigParam{
		Group: nc.Group, DataId: nc.DataId,
		Content: "cache:\n  addr: initial",
	}
	publish := func() {
		t.Helper()
		ok, err := client.client.PublishConfig(param)
		if err != nil || !ok {
			t.Fatalf("publish test config: ok=%t err=%v", ok, err)
		}
	}
	defer func() {
		if ok, err := client.client.DeleteConfig(param); err != nil || !ok {
			t.Errorf("delete test config: ok=%t err=%v", ok, err)
		}
	}()
	publish()
	// Publishing acknowledges persistence before the server cache necessarily sees it.
	for deadline := time.Now().Add(10 * time.Second); ; {
		got, err := client.client.GetConfig(param)
		if err == nil && got == param.Content {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("published config not yet readable: err=%v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}

	data, err := client.GetConfig()
	if err != nil || string(data) != param.Content {
		t.Fatalf("initial config read did not match: err=%v", err)
	}
	missing := &NacosClient{nc: nc, client: client.client}
	missing.nc.DataId += "-missing"
	if got, err := missing.GetConfig(); err == nil && len(got) != 0 {
		t.Fatal("missing config returned unexpected content")
	}
	missing.nc = nc
	missing.nc.Group += "-missing"
	if got, err := missing.GetConfig(); err == nil && len(got) != 0 {
		t.Fatal("missing group returned unexpected content")
	}
	publicNC := nc
	publicNC.Namespaceid = ""
	public := NewNacosClient(publicNC)
	defer public.client.CloseClient()
	if got, err := public.GetConfig(); err == nil && len(got) != 0 {
		t.Fatal("config unexpectedly visible in the public namespace")
	}
	var ac AppConf
	ac.InitConfig(client)
	if ac.Cache.Addr != "initial" {
		t.Fatal("initial app config did not match")
	}

	updates := make(configUpdateNotifyer, 10)
	ac.AddNotifyer(updates)
	ac.StartListen(client)
	defer func() {
		if err := client.client.CancelListenConfig(param); err != nil {
			t.Errorf("cancel listener: %v", err)
		}
	}()
	param.Content = "cache:\n  addr: updated"
	publish()
	timeout := time.After(30 * time.Second)
	for {
		select {
		case data := <-updates:
			if data == "updated" {
				return
			}
		case <-timeout:
			t.Fatal("configuration watch did not deliver updated value")
		}
	}
}
