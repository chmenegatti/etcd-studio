package service

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"etcdstudio/internal/domain"
	"etcdstudio/internal/etcd"
	"etcdstudio/internal/monitor"
	"etcdstudio/internal/settings"
	"etcdstudio/internal/testutil/etcdtest"
)

func TestMonitorService(t *testing.T) {
	srv := etcdtest.Start(t)
	m := etcd.NewManager(quietLog(), nil, time.Hour)
	t.Cleanup(m.CloseAll)
	ctx := context.Background()
	dead := "http://127.0.0.1:1"
	conn := domain.Connection{ID: "c", Name: "c", Endpoints: []string{srv.Endpoint, dead}, RequestTimeoutSec: 2, DialTimeoutSec: 1}
	if _, err := m.Connect(ctx, conn.Normalize(), etcd.Credentials{}); err != nil {
		t.Fatal(err)
	}
	st, err := monitor.Open(ctx, filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	var mu sync.Mutex
	var updates []MonitorUpdate
	svc := NewMonitorService(m, st, settings.DefaultMonitor(), func(u MonitorUpdate) {
		mu.Lock()
		updates = append(updates, u)
		mu.Unlock()
	}, quietLog())
	clock := time.Now()
	svc.now = func() time.Time { return clock }
	lastUpdate := func() MonitorUpdate {
		mu.Lock()
		defer mu.Unlock()
		return updates[len(updates)-1]
	}

	if err := svc.CollectNow(ctx, "outra"); domain.CodeOf(err) != domain.CodeNotConnected {
		t.Fatalf("sem sessão: %v", err)
	}

	// 1ª coleta: endpoint morto vira queda e alerta; o vivo tem métricas, sem taxa ainda
	if err := svc.CollectNow(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	u := lastUpdate()
	if u.ConnID != "c" || len(u.Alerts) != 1 || u.Alerts[0].Code != monitor.AlertEndpointDown || u.Alerts[0].Endpoint != dead {
		t.Fatalf("alertas %+v", u)
	}
	d, err := svc.Dashboard(ctx, "c", 3600)
	if err != nil {
		t.Fatal(err)
	}
	if !d.Connected || !d.Collecting || len(d.Endpoints) != 2 || !d.HasMetrics || d.Quorum == nil || !*d.Quorum || d.LeaderID == "" {
		t.Fatalf("painel %+v", d)
	}
	live := d.Endpoints[0]
	if live.Endpoint == dead {
		live = d.Endpoints[1]
	}
	if !live.Up || !live.HasMetrics || live.DBSize == 0 || live.Quota == 0 || live.MemBytes == nil || live.Reads != nil || live.Uptime.Pct != 100 {
		t.Fatalf("endpoint vivo %+v", live)
	}
	if len(d.Outages) != 1 || d.Outages[0].Endpoint != dead || d.Outages[0].End != 0 || d.Outages[0].Cut {
		t.Fatalf("queda em andamento %+v", d.Outages)
	}

	// 2ª coleta 10 s depois, com escritas e uma troca de líder simulada
	cli := srv.Client(t)
	for i := 0; i < 20; i++ {
		if _, err := cli.Put(ctx, "/m", "v"); err != nil {
			t.Fatal(err)
		}
	}
	svc.mu.Lock()
	svc.conns["c"].leaderID = "antigo"
	svc.mu.Unlock()
	clock = clock.Add(10 * time.Second)
	if err := svc.CollectNow(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	d, _ = svc.Dashboard(ctx, "c", 3600)
	for _, e := range d.Endpoints {
		if e.Endpoint != dead && (e.Writes == nil || *e.Writes < 1.9 || e.CPU == nil) {
			t.Fatalf("taxas %+v", e)
		}
	}
	if d.Events[0].Kind != monitor.EventLeader || d.LastLeader == 0 {
		t.Fatalf("troca de líder %+v", d.Events)
	}
	if !hasAlert(lastUpdate().Alerts, monitor.AlertLeaderChanged) {
		t.Fatalf("sem alerta de troca %+v", lastUpdate().Alerts)
	}
	if len(d.Series) != 2 || d.Series[0].Points[0].N == 0 {
		t.Fatalf("séries %+v", d.Series)
	}

	// desconectou: grava a parada; a queda fecha como "fim não visto"
	clock = clock.Add(5 * time.Second)
	NotifyMonitor(svc, etcd.StatusEvent{ID: "c", State: etcd.StateDisconnected})
	if u := lastUpdate(); !u.Stopped || len(u.Alerts) != 0 {
		t.Fatalf("parada %+v", u)
	}
	d, _ = svc.Dashboard(ctx, "c", 3600)
	if len(d.Outages) != 1 || !d.Outages[0].Cut || d.Outages[0].End != clock.UnixMilli() || d.At == 0 || len(d.Endpoints) != 2 {
		t.Fatalf("depois de parar %+v at %d", d.Outages, d.At)
	}
	if len(svc.Alerts(ctx)) != 0 {
		t.Fatal("alertas de conexão parada")
	}

	// laço automático: coleta ao iniciar e marca a parada ao encerrar
	svc.now = time.Now
	stop := StartMonitor(svc)
	deadline := time.Now().Add(5 * time.Second)
	for len(svc.Alerts(ctx)) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(svc.Alerts(ctx)["c"]) == 0 {
		t.Fatal("laço não coletou")
	}
	ConfigureMonitor(svc, settings.Monitor{Enabled: false, IntervalSec: 15, RetentionDays: 7})
	if !lastUpdate().Stopped || len(svc.Alerts(ctx)) != 0 {
		t.Fatal("desligar não parou a coleta")
	}
	stop()

	// coleta manual com a automática desligada: alertas só no painel
	if err := svc.CollectNow(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if u := lastUpdate(); !u.Manual || len(u.Alerts) == 0 {
		t.Fatalf("coleta manual %+v", u)
	}
	if len(svc.Alerts(ctx)) != 0 {
		t.Fatal("coleta manual foi para o selo")
	}
	if d, _ = svc.Dashboard(ctx, "c", 3600); d.AlertsAt == 0 || !hasAlert(d.Alerts, monitor.AlertEndpointDown) {
		t.Fatalf("painel sem os alertas da coleta manual %+v", d)
	}

	// conexão fechada: só os endpoints que ela tem hoje
	NotifyMonitor(svc, etcd.StatusEvent{ID: "c", State: etcd.StateDisconnected})
	m.Disconnect("c")
	SetMonitorEndpoints(svc, func(string) []string { return []string{srv.Endpoint} })
	if d, _ = svc.Dashboard(ctx, "c", 3600); len(d.Endpoints) != 1 || d.Endpoints[0].Endpoint != srv.Endpoint || len(d.Series) != 2 || d.AlertsAt != 0 {
		t.Fatalf("endpoint removido %+v", d.Endpoints)
	}

	if err := svc.ClearHistory(ctx, "c"); err != nil {
		t.Fatal(err)
	}
	if d, _ = svc.Dashboard(ctx, "c", 3600); len(d.Endpoints) != 0 || len(d.Events) != 0 || len(d.Series) != 0 {
		t.Fatalf("limpar %+v", d)
	}
	if d.Collecting {
		t.Fatal("coleta desligada aparece como coletando")
	}
}

func hasAlert(as []monitor.Alert, code string) bool {
	for _, a := range as {
		if a.Code == code {
			return true
		}
	}
	return false
}
