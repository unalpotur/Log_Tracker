package api

import (
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/provision"
)

func TestKubeAccessGuard(t *testing.T) {
	f := maintenanceFixture(t, false)
	f.login()
	f.register("edge")
	body := object{"ip": "192.0.2.1", "username": "operator", "password": "test-only", "fingerprint": "SHA256:" + strings.Repeat("A", 43), "action": "kube_on", "namespace": "vision", "confirm": true}
	reject := func(status int) { t.Helper(); f.call("POST", maintenancePath, body, "", status, nil) }
	reject(400) // explicit name confirmation is required
	body["confirmName"] = "edge"
	for _, ns := range []string{"", "*", "../prod", "two\nlines", "prod,other", "-prod", "prod-", "prod.us", "VISION", strings.Repeat("a", 64)} {
		body["namespace"] = ns
		reject(400)
	}
	body["namespace"] = "vision"
	reject(409) // old agent
	body["action"] = "update"
	reject(400)
	body["action"] = "kube_off"
	reject(400)
	delete(body, "namespace")
	reject(409)
	body["action"] = "kube_on"
	body["namespace"] = "vision"
	f.exec("INSERT INTO kube_clusters(agent_id,inventory) VALUES(1,'{}')")
	reject(409)
	f.exec("INSERT INTO managed_kube_access(agent_id,namespace) VALUES(1,'vision')")
	delete(body, "namespace")
	body["action"] = "remove"
	reject(409)
	if f.n("SELECT count(*) FROM agent_jobs") != 0 {
		t.Fatal("invalid operation reached SSH")
	}
}

func TestKubeAccessNeedsNewScopedInventory(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token := f.register("edge")
	job := installation{ID: "enable", AgentID: 1, kubeNamespace: "vision"}
	req := provision.Request{Target: provision.Target{IP: "192.0.2.1", Port: 22}}
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('enable',1,'kube_on','applying',1)")
	if err := f.s.saveMaintenance(job, req, "kube_on"); err != nil {
		t.Fatal(err)
	}
	var target maintenanceTarget
	f.call("GET", maintenancePath, nil, "", 200, &target)
	if target.KubeNamespace != "vision" || target.KubeReported {
		t.Fatal("unverified access reported as active")
	}
	inv := model.Inventory{Host: "edge", Sources: []model.Source{{Kind: "service", Name: "nginx", Key: "nginx.service", State: "running"}}}
	sync := func() {
		f.call("POST", "agent/sync", inv, token, 200, nil)
		f.exec("UPDATE agent_state SET instance='new',synced=500 WHERE agent_id=1")
	}
	verify := func(action, previous string, at int64, want bool) {
		t.Helper()
		got, err := f.s.verifiedKubeAccess(job, action, previous, at)
		if err != nil || got != want {
			t.Fatalf("%s expected %v, got %v (%v)", action, want, got, err)
		}
	}
	sync()
	verify("kube_on", "old", 500, false)
	inv.Cluster = &model.KubeCluster{Name: "kube-1", Namespaces: []string{"vision"}}
	sync()
	verify("kube_on", "old", 500, true)
	verify("kube_on", "new", 500, false)
	verify("kube_on", "old", 501, false)
	verify("kube_off", "old", 500, false)
	for _, bad := range []*model.KubeCluster{
		{Name: "kube-2", Namespaces: []string{"vision"}},
		{Name: "kube-1", Namespaces: []string{"other"}},
		{Name: "kube-1", Namespaces: []string{"vision", "other"}},
		{Name: "kube-1", Namespaces: []string{"vision"}, NodeInventory: true},
		{Name: "kube-1", Namespaces: []string{"vision"}, Issue: "denied"},
	} {
		inv.Cluster = bad
		sync()
		verify("kube_on", "old", 500, false)
	}
	f.exec("UPDATE agent_jobs SET finished=123,stage='ready'")
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('disable',1,'kube_off','applying',2)")
	job.ID = "disable"
	if err := f.s.saveMaintenance(job, req, "kube_off"); err != nil {
		t.Fatal(err)
	}
	inv.Cluster = nil
	sync()
	verify("kube_off", "old", 500, true)
	if f.n("SELECT count(*) FROM managed_kube_access") != 0 {
		t.Fatal("left managed access behind")
	}
}
