// Package automation descreve as rotinas (exportar, comparar, sincronizar,
// backup), valida os parâmetros e calcula a próxima execução agendada. A
// execução fica no serviço; aqui só há lógica pura.
package automation

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Tipos de rotina.
const (
	KindExport  = "export"  // exportar uma pasta para arquivo
	KindCompare = "compare" // comparar duas pastas (relatório opcional)
	KindSync    = "sync"    // sincronizar origem → destino (Change Preview)
	KindBackup  = "backup"  // backup da configuração do app
)

// Modos de agenda.
const (
	ModeManual   = "manual"
	ModeInterval = "interval"
	ModeDaily    = "daily"
	ModeWeekly   = "weekly"
)

// Situações de uma execução.
const (
	StatusRunning  = "running"
	StatusOK       = "ok"
	StatusFailed   = "failed"
	StatusPending  = "pending"  // sincronização esperando a confirmação no Change Preview
	StatusApplied  = "applied"  // pendente confirmada e aplicada
	StatusCanceled = "canceled" // interrompida ou pendente descartada
)

// Origem de uma execução.
const (
	TriggerManual   = "manual"
	TriggerSchedule = "schedule"
)

// Tetos.
const (
	MaxRoutines    = 100
	MaxName        = 80
	MaxDescription = 500
	MinIntervalMin = 5
	MaxIntervalMin = 7 * 24 * 60
	MaxKeepFiles   = 1000
	MaxRunsKept    = 50 // por rotina
)

// Schedule é quando a rotina roda sozinha (só com o app aberto).
type Schedule struct {
	Mode     string `json:"mode"`
	EveryMin int    `json:"everyMin,omitempty"` // interval
	At       string `json:"at,omitempty"`       // daily/weekly: "HH:MM" (hora local)
	Days     []int  `json:"days,omitempty"`     // weekly: 0 = domingo … 6 = sábado
}

// Routine é uma rotina cadastrada.
type Routine struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Kind        string   `json:"kind"`
	Enabled     bool     `json:"enabled"` // agenda ligada (rodar à mão vale sempre)
	Schedule    Schedule `json:"schedule"`

	// Origem (exportar, comparar, sincronizar).
	ConnID   string `json:"connId,omitempty"`
	PrefixID string `json:"prefixId,omitempty"`
	// Destino (comparar, sincronizar).
	TargetConnID   string `json:"targetConnId,omitempty"`
	TargetPrefixID string `json:"targetPrefixId,omitempty"`

	// Format: exportar (json|yaml|etcdstudio) ou relatório da comparação
	// (json|csv|html; vazio = sem relatório).
	Format string `json:"format,omitempty"`
	// Folder: pasta dos arquivos gerados (exportar, backup, relatório).
	Folder string `json:"folder,omitempty"`
	// KeepFiles: guarda só os N arquivos mais novos desta rotina (0 = todos).
	KeepFiles int `json:"keepFiles,omitempty"`

	// DeleteExtra (sincronizar): excluir do destino o que não existe na origem.
	DeleteExtra bool `json:"deleteExtra,omitempty"`
	// NoConfirm (sincronizar): aplicar sem Change Preview. Nunca em PROD nem
	// em conexão somente leitura (conferido de novo a cada execução).
	NoConfirm bool `json:"noConfirm,omitempty"`

	UpdatedAt int64 `json:"updatedAt"`
}

// Run é uma execução de rotina.
type Run struct {
	ID        string `json:"id"`
	RoutineID string `json:"routineId"`
	Trigger   string `json:"trigger"`
	Status    string `json:"status"`
	StartedAt int64  `json:"startedAt"`
	EndedAt   int64  `json:"endedAt,omitempty"`
	// Summary: o que foi feito, em texto curto (ex.: "/app/ → arquivo").
	Summary string `json:"summary,omitempty"`
	File    string `json:"file,omitempty"` // arquivo gerado
	Keys    int    `json:"keys,omitempty"` // chaves exportadas ou lidas
	// Comparação: contagens. Sincronização: mudanças planejadas/aplicadas.
	Identical   int    `json:"identical,omitempty"`
	Different   int    `json:"different,omitempty"`
	OnlySource  int    `json:"onlySource,omitempty"`
	OnlyTarget  int    `json:"onlyTarget,omitempty"`
	Changes     int    `json:"changes,omitempty"`
	Done        int    `json:"done,omitempty"`
	Failed      int    `json:"failed,omitempty"`
	Skipped     int    `json:"skipped,omitempty"`
	OperationID int64  `json:"operationId,omitempty"` // audit trail
	ErrorCode   string `json:"errorCode,omitempty"`
	Error       string `json:"error,omitempty"`
	// FileMissing (só na leitura): o arquivo gerado não existe mais.
	FileMissing bool `json:"fileMissing,omitempty"`
}

// Error é um parâmetro inválido, com o motivo traduzível no frontend.
type Error struct {
	Reason string
	Params map[string]string
}

func (e *Error) Error() string { return e.Reason }

func fail(reason string, kv ...string) *Error {
	e := &Error{Reason: reason, Params: map[string]string{}}
	for i := 0; i+1 < len(kv); i += 2 {
		e.Params[kv[i]] = kv[i+1]
	}
	return e
}

var hhmm = regexp.MustCompile(`^([01]\d|2[0-3]):([0-5]\d)$`)

var formats = map[string][]string{
	KindExport:  {"json", "yaml", "etcdstudio"},
	KindCompare: {"", "json", "csv", "html"},
}

// Normalize limpa espaços, ordena e tira repetidos dos dias.
func Normalize(r Routine) Routine {
	r.Name, r.Description = strings.TrimSpace(r.Name), strings.TrimSpace(r.Description)
	r.Folder = strings.TrimSpace(r.Folder)
	r.Schedule.At = strings.TrimSpace(r.Schedule.At)
	if r.Schedule.Mode == "" {
		r.Schedule.Mode = ModeManual
	}
	if r.Schedule.Mode != ModeWeekly {
		r.Schedule.Days = nil
	} else {
		seen := map[int]bool{}
		days := []int{}
		for _, d := range r.Schedule.Days {
			if d >= 0 && d <= 6 && !seen[d] {
				seen[d] = true
				days = append(days, d)
			}
		}
		sort.Ints(days)
		r.Schedule.Days = days
	}
	if r.Schedule.Mode != ModeInterval {
		r.Schedule.EveryMin = 0
	}
	if r.Schedule.Mode != ModeDaily && r.Schedule.Mode != ModeWeekly {
		r.Schedule.At = ""
	}
	if r.Kind != KindSync {
		r.DeleteExtra, r.NoConfirm = false, false
	}
	if r.Kind != KindCompare && r.Kind != KindSync {
		r.TargetConnID, r.TargetPrefixID = "", ""
	}
	if r.Kind == KindBackup {
		r.ConnID, r.PrefixID = "", ""
	}
	if r.Kind == KindSync || r.Kind == KindBackup {
		r.Format = ""
	}
	if r.Kind == KindSync {
		r.Folder, r.KeepFiles = "", 0
	}
	if r.Kind == KindCompare && r.Format == "" {
		r.Folder, r.KeepFiles = "", 0
	}
	return r
}

// NeedsFolder diz se a rotina grava arquivo.
func NeedsFolder(r Routine) bool {
	return r.Kind == KindExport || r.Kind == KindBackup || (r.Kind == KindCompare && r.Format != "")
}

// Check confere uma rotina já normalizada (sem as conexões, que o serviço
// confere contra o workspace).
func Check(r Routine) error {
	switch {
	case r.Name == "":
		return fail("auto_name")
	case len([]rune(r.Name)) > MaxName:
		return fail("auto_name_long", "max", strconv.Itoa(MaxName))
	case len([]rune(r.Description)) > MaxDescription:
		return fail("auto_description_long", "max", strconv.Itoa(MaxDescription))
	}
	switch r.Kind {
	case KindExport, KindCompare, KindSync, KindBackup:
	default:
		return fail("auto_kind")
	}
	if r.Kind != KindBackup && r.ConnID == "" {
		return fail("auto_source")
	}
	if (r.Kind == KindCompare || r.Kind == KindSync) && r.TargetConnID == "" {
		return fail("auto_target")
	}
	if ok := formats[r.Kind]; ok != nil && !contains(ok, r.Format) {
		return fail("auto_format")
	}
	if NeedsFolder(r) {
		if r.Folder == "" || !filepath.IsAbs(r.Folder) {
			return fail("auto_folder")
		}
	}
	if r.KeepFiles < 0 || r.KeepFiles > MaxKeepFiles {
		return fail("auto_keep", "max", strconv.Itoa(MaxKeepFiles))
	}
	s := r.Schedule
	switch s.Mode {
	case ModeManual:
	case ModeInterval:
		if s.EveryMin < MinIntervalMin || s.EveryMin > MaxIntervalMin {
			return fail("auto_interval", "min", strconv.Itoa(MinIntervalMin), "max", strconv.Itoa(MaxIntervalMin))
		}
	case ModeDaily, ModeWeekly:
		if !hhmm.MatchString(s.At) {
			return fail("auto_time")
		}
		if s.Mode == ModeWeekly && len(s.Days) == 0 {
			return fail("auto_days")
		}
	default:
		return fail("auto_mode")
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// Next devolve a próxima execução agendada depois de after (zero = sem
// agenda). Hora local: "todo dia às 02:00" segue o relógio do computador.
func Next(r Routine, after time.Time) time.Time {
	if !r.Enabled {
		return time.Time{}
	}
	s := r.Schedule
	switch s.Mode {
	case ModeInterval:
		if s.EveryMin <= 0 {
			return time.Time{}
		}
		return after.Add(time.Duration(s.EveryMin) * time.Minute).Truncate(time.Second)
	case ModeDaily, ModeWeekly:
		m := hhmm.FindStringSubmatch(s.At)
		if m == nil {
			return time.Time{}
		}
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		allowed := map[int]bool{}
		for _, d := range s.Days {
			allowed[d] = true
		}
		loc := after.Location()
		y, mo, d := after.Date()
		for i := 0; i <= 8; i++ {
			t := time.Date(y, mo, d+i, h, mi, 0, 0, loc)
			if !t.After(after) {
				continue
			}
			if s.Mode == ModeWeekly && !allowed[int(t.Weekday())] {
				continue
			}
			return t
		}
	}
	return time.Time{}
}

// Slug é o nome da rotina em arquivo: minúsculas, sem acento, hífens.
func Slug(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(name) {
		r = fold(r)
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.TrimSuffix(b.String(), "-")
	if len(s) > 40 {
		s = strings.TrimSuffix(s[:40], "-")
	}
	if s == "" {
		s = "rotina"
	}
	return s
}

func fold(r rune) rune {
	switch {
	case strings.ContainsRune("áàâãä", r):
		return 'a'
	case strings.ContainsRune("éèêë", r):
		return 'e'
	case strings.ContainsRune("íìîï", r):
		return 'i'
	case strings.ContainsRune("óòôõö", r):
		return 'o'
	case strings.ContainsRune("úùûü", r):
		return 'u'
	case r == 'ç':
		return 'c'
	case r == 'ñ':
		return 'n'
	}
	if r > unicode.MaxASCII {
		return '-'
	}
	return r
}

// Ext é a extensão do arquivo gerado.
func Ext(r Routine) string {
	switch {
	case r.Kind == KindBackup:
		return "etcdstudio-config"
	case r.Format == "yaml":
		return "yaml"
	case r.Format == "etcdstudio":
		return "etcdstudio"
	case r.Format == "":
		return "json"
	}
	return r.Format
}

// FileName monta o arquivo da execução: <slug>-<AAAAMMDD-HHMMSS>.<ext>.
func FileName(r Routine, at time.Time) string {
	return fmt.Sprintf("%s-%s.%s", Slug(r.Name), at.Format("20060102-150405"), Ext(r))
}

var stampRE = regexp.MustCompile(`^\d{8}-\d{6}$`)

// Prune apaga os arquivos mais antigos desta rotina na pasta, deixando keep
// (0 = não apaga). Só toca em arquivos com o nome exato do padrão.
func Prune(r Routine, keep int) ([]string, error) {
	if keep <= 0 || r.Folder == "" {
		return nil, nil
	}
	prefix, suffix := Slug(r.Name)+"-", "."+Ext(r)
	entries, err := os.ReadDir(r.Folder)
	if err != nil {
		return nil, err
	}
	var mine []string
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasPrefix(n, prefix) && strings.HasSuffix(n, suffix) &&
			stampRE.MatchString(strings.TrimSuffix(strings.TrimPrefix(n, prefix), suffix)) {
			mine = append(mine, n)
		}
	}
	sort.Strings(mine) // o carimbo ordena pela data
	var removed []string
	for len(mine) > keep {
		p := filepath.Join(r.Folder, mine[0])
		if err := os.Remove(p); err != nil {
			return removed, err
		}
		removed = append(removed, p)
		mine = mine[1:]
	}
	return removed, nil
}
