package automation

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func reason(err error) string {
	if e, ok := err.(*Error); ok {
		return e.Reason
	}
	return ""
}

func TestCheck(t *testing.T) {
	ok := Routine{Name: "Exportar app", Kind: KindExport, ConnID: "c1", Format: "json", Folder: filepath.Join(os.TempDir(), "x"), Schedule: Schedule{Mode: ModeDaily, At: "02:30"}}
	if err := Check(Normalize(ok)); err != nil {
		t.Fatal(err)
	}
	mod := func(f func(*Routine)) Routine { r := ok; f(&r); return Normalize(r) }
	cases := map[string]Routine{
		"auto_name":     mod(func(r *Routine) { r.Name = "  " }),
		"auto_kind":     mod(func(r *Routine) { r.Kind = "x" }),
		"auto_source":   mod(func(r *Routine) { r.ConnID = "" }),
		"auto_format":   mod(func(r *Routine) { r.Format = "csv" }),
		"auto_folder":   mod(func(r *Routine) { r.Folder = "relativa" }),
		"auto_time":     mod(func(r *Routine) { r.Schedule.At = "24:00" }),
		"auto_interval": mod(func(r *Routine) { r.Schedule = Schedule{Mode: ModeInterval, EveryMin: 1} }),
		"auto_days":     mod(func(r *Routine) { r.Schedule = Schedule{Mode: ModeWeekly, At: "08:00", Days: []int{9}} }),
		"auto_target":   mod(func(r *Routine) { r.Kind = KindSync }),
		"auto_mode":     mod(func(r *Routine) { r.Schedule.Mode = "cron" }),
	}
	for want, r := range cases {
		if got := reason(Check(r)); got != want {
			t.Errorf("%s: %q", want, got)
		}
	}
	// comparação sem relatório não pede pasta; backup não pede conexão
	if err := Check(Normalize(Routine{Name: "c", Kind: KindCompare, ConnID: "a", TargetConnID: "b"})); err != nil {
		t.Fatal(err)
	}
	if err := Check(Normalize(Routine{Name: "b", Kind: KindBackup, Folder: os.TempDir()})); err != nil {
		t.Fatal(err)
	}
	// sem confirmação só existe em sincronizar
	if r := Normalize(Routine{Name: "e", Kind: KindExport, NoConfirm: true}); r.NoConfirm {
		t.Fatal("noConfirm fora de sync")
	}
}

func TestNext(t *testing.T) {
	loc := time.FixedZone("BRT", -3*3600)
	base := time.Date(2026, 12, 5, 10, 15, 0, 0, loc) // sábado
	r := Routine{Enabled: true, Schedule: Schedule{Mode: ModeInterval, EveryMin: 30}}
	if got := Next(r, base); !got.Equal(base.Add(30 * time.Minute)) {
		t.Fatalf("intervalo %v", got)
	}
	r.Schedule = Schedule{Mode: ModeDaily, At: "02:00"}
	if got := Next(r, base); !got.Equal(time.Date(2026, 12, 6, 2, 0, 0, 0, loc)) {
		t.Fatalf("diária %v", got)
	}
	r.Schedule = Schedule{Mode: ModeDaily, At: "10:15"} // exatamente agora: amanhã
	if got := Next(r, base); got.Day() != 6 {
		t.Fatalf("diária no instante %v", got)
	}
	r.Schedule = Schedule{Mode: ModeWeekly, At: "09:00", Days: []int{1, 3}} // seg e qua
	if got := Next(r, base); !got.Equal(time.Date(2026, 12, 7, 9, 0, 0, 0, loc)) {
		t.Fatalf("semanal %v", got)
	}
	r.Enabled = false
	if !Next(r, base).IsZero() {
		t.Fatal("desligada")
	}
	r = Routine{Enabled: true, Schedule: Schedule{Mode: ModeManual}}
	if !Next(r, base).IsZero() {
		t.Fatal("manual")
	}
}

func TestSlugFileAndPrune(t *testing.T) {
	if s := Slug("Exportação diária — Pagamentos!"); s != "exportacao-diaria-pagamentos" {
		t.Fatalf("slug %q", s)
	}
	dir := t.TempDir()
	r := Routine{Name: "Backup App", Kind: KindExport, Format: "yaml", Folder: dir}
	at := time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)
	if n := FileName(r, at); n != "backup-app-20261205-010203.yaml" {
		t.Fatalf("arquivo %q", n)
	}
	for i := 0; i < 4; i++ {
		_ = os.WriteFile(filepath.Join(dir, FileName(r, at.Add(time.Duration(i)*time.Hour))), nil, 0o600)
	}
	_ = os.WriteFile(filepath.Join(dir, "backup-app-notas.yaml"), nil, 0o600) // fora do padrão: fica
	_ = os.WriteFile(filepath.Join(dir, "outra-20261205-010203.yaml"), nil, 0o600)
	removed, err := Prune(r, 2)
	if err != nil || len(removed) != 2 {
		t.Fatalf("%v %v", removed, err)
	}
	left, _ := os.ReadDir(dir)
	if len(left) != 4 {
		t.Fatalf("sobrou %d", len(left))
	}
	if _, err := os.Stat(filepath.Join(dir, FileName(r, at.Add(3*time.Hour)))); err != nil {
		t.Fatal("apagou o mais novo")
	}
}
