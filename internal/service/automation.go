package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"path/filepath"

	"etcdstudio/internal/automation"
	"etcdstudio/internal/batch"
	"etcdstudio/internal/domain"
	"etcdstudio/internal/explorer"
	"etcdstudio/internal/store"
)

// EventAutomationRun avisa o começo e o fim de cada execução (dados: Run).
const EventAutomationRun = "automation:run"

// Arquivos de automação no workspace.
const (
	FileAutomations   = "automations.json"
	FileAutomationRun = "automation-runs.json"
)

const (
	schedulerTick = 15 * time.Second
	diffPoll      = 200 * time.Millisecond
)

// stopWait: quanto a parada espera as execuções (variável para o teste).
var stopWait = 10 * time.Second

// AutomationDeps é o que as rotinas usam do resto do app.
type AutomationDeps struct {
	// Conn devolve a conexão do workspace ativo.
	Conn func(id string) (domain.Connection, error)
	// Ensure conecta se ainda não há sessão (segredos guardados; sem senha
	// disponível devolve password_required).
	Ensure func(ctx context.Context, id string) error
	Export func(ctx context.Context, connID string, items []batch.Source, format, path string) (ExportResult, error)
	Backup func(ctx context.Context, path string) (int, error)
	Diff   *EnvDiffService
	Batch  *BatchService
}

// AutomationService cadastra e executa rotinas, sob demanda ou agendadas
// enquanto o app está aberto (E17).
type AutomationService struct {
	routines *store.ListFile[automation.Routine]
	runs     *store.ListFile[automation.Run]
	deps     AutomationDeps
	emit     func(name string, data any)
	log      *slog.Logger
	now      func() time.Time

	mu     sync.Mutex
	next   map[string]time.Time // routineID → próxima execução agendada
	active map[string]context.CancelFunc
	// wg da geração atual: a parada que passa do tempo deixa o Wait antigo
	// rodando, e religar não pode reaproveitar o mesmo WaitGroup.
	wg      *sync.WaitGroup
	stop    chan struct{}
	wake    chan struct{}
	started bool
	// gen sobe a cada parada (troca de workspace): execução de uma geração
	// antiga que termina depois não grava no arquivo do workspace novo.
	gen uint64
}

func NewAutomationService(routines *store.ListFile[automation.Routine], runs *store.ListFile[automation.Run], deps AutomationDeps, emit func(string, any), log *slog.Logger) *AutomationService {
	return &AutomationService{routines: routines, runs: runs, deps: deps, emit: emit, log: log, now: time.Now,
		next: map[string]time.Time{}, active: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1), wg: &sync.WaitGroup{}}
}

// RoutineView é a rotina com o estado para a lista.
type RoutineView struct {
	automation.Routine
	NextAt  int64           `json:"nextAt"` // 0 = sem agenda
	Running bool            `json:"running"`
	Last    *automation.Run `json:"last,omitempty"`
	Pending string          `json:"pending,omitempty"` // execução esperando confirmação
}

func autoErr(err error) error {
	var ae *automation.Error
	if !errors.As(err, &ae) {
		return err
	}
	e := domain.NewError(domain.CodeInvalidArgument, "rotina inválida: "+ae.Reason).WithDetail("reason", ae.Reason)
	for k, v := range ae.Params {
		e = e.WithDetail(k, v)
	}
	return e
}

func autoInvalid(reason string, kv ...string) error {
	return autoErr(&automation.Error{Reason: reason, Params: pairs(kv)})
}

func pairs(kv []string) map[string]string {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return m
}

func newRunID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// List devolve as rotinas com a próxima execução e a última.
func (s *AutomationService) List(ctx context.Context) ([]RoutineView, error) {
	list, err := s.routines.List()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler automações", err)
	}
	runs, err := s.runs.List()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler execuções", err)
	}
	last := map[string]*automation.Run{}
	pending := map[string]string{}
	for i := range runs {
		r := &runs[i]
		if l := last[r.RoutineID]; l == nil || r.StartedAt > l.StartedAt {
			last[r.RoutineID] = r
		}
		if r.Status == automation.StatusPending {
			pending[r.RoutineID] = r.ID
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]RoutineView, 0, len(list))
	for _, r := range list {
		v := RoutineView{Routine: r, Last: last[r.ID], Pending: pending[r.ID]}
		if t := s.next[r.ID]; !t.IsZero() {
			v.NextAt = t.UnixMilli()
		}
		_, v.Running = s.active[r.ID]
		out = append(out, v)
	}
	return out, nil
}

// checkConns confere as conexões da rotina no workspace e as regras que
// dependem delas (sincronizar sem confirmação nunca em PROD).
func (s *AutomationService) checkConns(r automation.Routine) error {
	get := func(id string) (domain.Connection, error) {
		c, err := s.deps.Conn(id)
		if err != nil {
			return c, autoInvalid("auto_conn_missing")
		}
		return c, nil
	}
	if r.ConnID != "" {
		if _, err := get(r.ConnID); err != nil {
			return err
		}
	}
	if r.TargetConnID == "" {
		return nil
	}
	tgt, err := get(r.TargetConnID)
	if err != nil {
		return err
	}
	if r.Kind == automation.KindSync {
		if tgt.ReadOnly {
			return autoInvalid("auto_target_readonly")
		}
		if r.NoConfirm && tgt.Environment == domain.EnvProd {
			return autoInvalid("auto_noconfirm_prod")
		}
		if r.ConnID == r.TargetConnID {
			a, errA := explorer.FromID(r.PrefixID)
			b, errB := explorer.FromID(r.TargetPrefixID)
			if errA != nil || errB != nil || strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
				return autoInvalid("auto_same_folder")
			}
		}
	}
	return nil
}

// Save cria (ID vazio) ou altera uma rotina.
func (s *AutomationService) Save(ctx context.Context, r automation.Routine) (RoutineView, error) {
	r = automation.Normalize(r)
	if err := automation.Check(r); err != nil {
		return RoutineView{}, autoErr(err)
	}
	for _, id := range []string{r.PrefixID, r.TargetPrefixID} {
		if _, err := explorer.FromID(id); err != nil {
			return RoutineView{}, autoInvalid("auto_prefix")
		}
	}
	if err := s.checkConns(r); err != nil {
		return RoutineView{}, err
	}
	r.UpdatedAt = s.now().UnixMilli()
	_, err := s.routines.Update(func(list []automation.Routine) ([]automation.Routine, error) {
		for _, x := range list {
			if x.ID != r.ID && strings.EqualFold(x.Name, r.Name) {
				return nil, autoInvalid("auto_name_taken", "name", r.Name)
			}
			// "manter N" reconhece os arquivos pelo nome: duas rotinas com o
			// mesmo padrão na mesma pasta apagariam os arquivos uma da outra
			if x.ID != r.ID && automation.NeedsFolder(x) && automation.NeedsFolder(r) &&
				filepath.Clean(x.Folder) == filepath.Clean(r.Folder) && automation.Ext(x) == automation.Ext(r) &&
				automation.Slug(x.Name) == automation.Slug(r.Name) {
				return nil, autoInvalid("auto_file_clash", "name", x.Name)
			}
		}
		if r.ID != "" {
			for i := range list {
				if list[i].ID == r.ID {
					list[i] = r
					return list, nil
				}
			}
			return nil, domain.NewError(domain.CodeNotFound, "rotina não encontrada")
		}
		if len(list) >= automation.MaxRoutines {
			return nil, autoInvalid("auto_many", "max", strconv.Itoa(automation.MaxRoutines))
		}
		r.ID = newRunID()
		return append(list, r), nil
	})
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			return RoutineView{}, err
		}
		return RoutineView{}, domain.Wrap(domain.CodeInternal, "gravar automações", err)
	}
	s.mu.Lock()
	s.schedule(r, s.now())
	_, running := s.active[r.ID]
	next := s.next[r.ID]
	s.mu.Unlock()
	s.poke()
	v := RoutineView{Routine: r, Running: running}
	if !next.IsZero() {
		v.NextAt = next.UnixMilli()
	}
	return v, nil
}

// Delete remove a rotina e as execuções dela (a que estiver rodando para).
func (s *AutomationService) Delete(ctx context.Context, id string) error {
	if _, err := s.routines.Update(func(list []automation.Routine) ([]automation.Routine, error) {
		out := list[:0]
		for _, x := range list {
			if x.ID != id {
				out = append(out, x)
			}
		}
		return out, nil
	}); err != nil {
		return domain.Wrap(domain.CodeInternal, "gravar automações", err)
	}
	s.mu.Lock()
	delete(s.next, id)
	if cancel := s.active[id]; cancel != nil {
		cancel()
	}
	s.mu.Unlock()
	if _, err := s.runs.Update(func(runs []automation.Run) ([]automation.Run, error) {
		out := runs[:0]
		for _, r := range runs {
			if r.RoutineID != id {
				out = append(out, r)
			}
		}
		return out, nil
	}); err != nil {
		s.log.Warn("automação: apagar execuções", "err", err)
	}
	return nil
}

// Runs devolve as execuções de uma rotina, a mais nova primeiro.
func (s *AutomationService) Runs(ctx context.Context, routineID string) ([]automation.Run, error) {
	runs, err := s.runs.List()
	if err != nil {
		return nil, domain.Wrap(domain.CodeInternal, "ler execuções", err)
	}
	out := []automation.Run{}
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].RoutineID == routineID {
			r := runs[i]
			if r.File != "" {
				if _, err := os.Stat(r.File); err != nil {
					r.FileMissing = true // apagado por "manter N" ou à mão
				}
			}
			out = append(out, r)
		}
	}
	return out, nil
}

func (s *AutomationService) routine(id string) (automation.Routine, error) {
	list, err := s.routines.List()
	if err != nil {
		return automation.Routine{}, domain.Wrap(domain.CodeInternal, "ler automações", err)
	}
	for _, r := range list {
		if r.ID == id {
			return r, nil
		}
	}
	return automation.Routine{}, domain.NewError(domain.CodeNotFound, "rotina não encontrada")
}

// Run executa a rotina agora, em segundo plano. O fim chega pelo evento.
func (s *AutomationService) Run(ctx context.Context, id string) (automation.Run, error) {
	r, err := s.routine(id)
	if err != nil {
		return automation.Run{}, err
	}
	run, ok := s.launch(r, automation.TriggerManual)
	if !ok {
		return automation.Run{}, domain.NewError(domain.CodeConflict, "a rotina já está rodando").WithDetail("reason", "auto_running")
	}
	return run, nil
}

// Cancel interrompe a execução em andamento da rotina.
func (s *AutomationService) Cancel(ctx context.Context, id string) {
	s.mu.Lock()
	cancel := s.active[id]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PlanSync refaz a comparação e monta o Change Preview de uma execução
// pendente (o plano é aplicado por BatchService.Apply, com a confirmação de
// sempre). A comparação é nova: vale o estado de agora.
func (s *AutomationService) PlanSync(ctx context.Context, runID string) (Preview, error) {
	run, err := s.runByID(runID)
	if err != nil {
		return Preview{}, err
	}
	if run.Status != automation.StatusPending {
		return Preview{}, domain.NewError(domain.CodeConflict, "a execução não está esperando confirmação").WithDetail("reason", "auto_not_pending")
	}
	r, err := s.routine(run.RoutineID)
	if err != nil {
		return Preview{}, err
	}
	if r.Kind != automation.KindSync {
		return Preview{}, domain.NewError(domain.CodeConflict, "a rotina não é mais de sincronização").WithDetail("reason", "auto_not_pending")
	}
	if err := s.checkConns(r); err != nil {
		return Preview{}, err
	}
	pv, _, err := s.planSync(ctx, r)
	if err != nil {
		return Preview{}, err
	}
	RelabelPlan(s.deps.Batch, pv.PlanID, routineLabel(r, pv.Summary))
	pv.Summary = routineLabel(r, pv.Summary)
	return pv, nil
}

// Applied marca a execução pendente como aplicada (o frontend avisa depois
// do relatório do Change Preview).
func (s *AutomationService) Applied(ctx context.Context, runID string, operationID int64, done, failed, skipped int) error {
	return s.finishPending(runID, func(r *automation.Run) {
		r.Status, r.OperationID, r.Done, r.Failed, r.Skipped = automation.StatusApplied, operationID, done, failed, skipped
		if failed > 0 {
			r.Status, r.ErrorCode = automation.StatusFailed, "auto_sync_partial"
		}
	})
}

// Dismiss descarta uma execução pendente (nada é gravado no etcd).
func (s *AutomationService) Dismiss(ctx context.Context, runID string) error {
	return s.finishPending(runID, func(r *automation.Run) { r.Status = automation.StatusCanceled })
}

func (s *AutomationService) finishPending(runID string, fn func(*automation.Run)) error {
	var out automation.Run
	_, err := s.runs.Update(func(runs []automation.Run) ([]automation.Run, error) {
		for i := range runs {
			if runs[i].ID == runID {
				if runs[i].Status != automation.StatusPending {
					return nil, domain.NewError(domain.CodeConflict, "a execução não está esperando confirmação").WithDetail("reason", "auto_not_pending")
				}
				fn(&runs[i]) // EndedAt fica o da execução (não conta a espera pela revisão)
				out = runs[i]
				return runs, nil
			}
		}
		return nil, domain.NewError(domain.CodeNotFound, "execução não encontrada")
	})
	if err != nil {
		var de *domain.Error
		if errors.As(err, &de) {
			return err
		}
		return domain.Wrap(domain.CodeInternal, "gravar execuções", err)
	}
	s.emit(EventAutomationRun, out)
	return nil
}

func (s *AutomationService) runByID(id string) (automation.Run, error) {
	runs, err := s.runs.List()
	if err != nil {
		return automation.Run{}, domain.Wrap(domain.CodeInternal, "ler execuções", err)
	}
	for _, r := range runs {
		if r.ID == id {
			return r, nil
		}
	}
	return automation.Run{}, domain.NewError(domain.CodeNotFound, "execução não encontrada")
}

// ScheduledCount: rotinas com agenda ligada (bandeja).
func ScheduledCount(s *AutomationService) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, t := range s.next {
		if !t.IsZero() {
			n++
		}
	}
	return n
}

// ---- agenda ----

// schedule recalcula a próxima execução (com mu).
func (s *AutomationService) schedule(r automation.Routine, after time.Time) {
	if t := automation.Next(r, after); !t.IsZero() {
		s.next[r.ID] = t
	} else {
		delete(s.next, r.ID)
	}
}

func (s *AutomationService) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// StartAutomations liga a agenda do workspace ativo. Execuções perdidas com
// o app fechado não são recuperadas: a próxima conta a partir de agora.
func StartAutomations(s *AutomationService) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.started = true
	s.wg = &sync.WaitGroup{}
	wg := s.wg
	s.stop = make(chan struct{})
	s.next = map[string]time.Time{}
	stop := s.stop
	s.mu.Unlock()
	if list, err := s.routines.List(); err == nil {
		now := s.now()
		s.mu.Lock()
		for _, r := range list {
			s.schedule(r, now)
		}
		s.mu.Unlock()
	} else {
		s.log.Warn("automação: ler rotinas", "err", err)
	}
	s.markInterrupted()
	wg.Add(1)
	go func() {
		defer wg.Done()
		t := time.NewTicker(schedulerTick)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			case <-s.wake:
			}
			s.due()
		}
	}()
}

// markInterrupted: execuções gravadas como "rodando" que não estão ativas
// (app encerrado no meio, ou que passaram do tempo na troca) viram falha.
func (s *AutomationService) markInterrupted() {
	s.mu.Lock()
	active := make(map[string]bool, len(s.active))
	for id := range s.active {
		active[id] = true
	}
	s.mu.Unlock()
	if _, err := s.runs.Update(func(runs []automation.Run) ([]automation.Run, error) {
		for i := range runs {
			if runs[i].Status == automation.StatusRunning && !active[runs[i].RoutineID] {
				runs[i].Status, runs[i].ErrorCode, runs[i].Error = automation.StatusFailed, "auto_interrupted", "execução interrompida"
				if runs[i].EndedAt == 0 {
					runs[i].EndedAt = runs[i].StartedAt
				}
			}
		}
		return runs, nil
	}); err != nil {
		s.log.Warn("automação: marcar interrompidas", "err", err)
	}
}

// StopAutomations para a agenda e as execuções em andamento, esperando que
// terminem (troca de workspace, fim do app): nada de um workspace é gravado
// no outro.
func StopAutomations(s *AutomationService) {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	s.gen++
	close(s.stop)
	for _, cancel := range s.active {
		cancel()
	}
	s.next = map[string]time.Time{}
	wg := s.wg
	s.mu.Unlock()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(stopWait):
		s.log.Warn("automação: execuções não pararam a tempo")
	}
}

// due dispara as rotinas vencidas.
func (s *AutomationService) due() {
	list, err := s.routines.List()
	if err != nil {
		s.log.Warn("automação: ler rotinas", "err", err)
		return
	}
	now := s.now()
	for _, r := range list {
		s.mu.Lock()
		t, ok := s.next[r.ID]
		_, running := s.active[r.ID]
		if ok && !now.Before(t) && running {
			s.schedule(r, now) // ainda rodando a anterior: pula esta vez
		}
		s.mu.Unlock()
		if ok && !now.Before(t) && !running {
			s.launch(r, automation.TriggerSchedule)
		}
	}
}

// launch registra e roda a rotina em segundo plano; false se já roda.
func (s *AutomationService) launch(r automation.Routine, trigger string) (automation.Run, bool) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if _, busy := s.active[r.ID]; busy || (trigger == automation.TriggerSchedule && !s.started) {
		s.mu.Unlock()
		cancel()
		return automation.Run{}, false
	}
	s.active[r.ID] = cancel
	wg := s.wg
	wg.Add(1)
	gen := s.gen
	s.mu.Unlock()
	run := automation.Run{ID: newRunID(), RoutineID: r.ID, Trigger: trigger, Status: automation.StatusRunning, StartedAt: s.now().UnixMilli()}
	s.saveRun(run)
	s.emit(EventAutomationRun, run)
	first := run // a goroutine mexe em run: quem chamou recebe a cópia do começo
	go func() {
		defer wg.Done()
		defer cancel()
		s.execute(ctx, r, &run)
		run.EndedAt = s.now().UnixMilli()
		s.mu.Lock()
		delete(s.active, r.ID)
		current := gen == s.gen
		if s.started && current {
			if cur, err := s.routineLocked(r.ID); err == nil {
				s.schedule(cur, s.now())
			}
		}
		s.mu.Unlock()
		if !current {
			// o workspace mudou: o arquivo de execuções agora é o do outro
			s.log.Warn("automação: execução terminou depois da troca de workspace", "routine", r.ID, "status", run.Status)
			return
		}
		s.saveRun(run)
		s.emit(EventAutomationRun, run)
		lvl := slog.LevelInfo
		if run.Status == automation.StatusFailed {
			lvl = slog.LevelWarn
		}
		s.log.Log(context.Background(), lvl, "rotina executada", "routine", r.ID, "kind", r.Kind, "trigger", trigger, "status", run.Status, "code", run.ErrorCode)
	}()
	return first, true
}

// routineLocked relê a rotina (pode ter mudado durante a execução).
func (s *AutomationService) routineLocked(id string) (automation.Routine, error) {
	list, err := s.routines.List()
	if err != nil {
		return automation.Routine{}, err
	}
	for _, r := range list {
		if r.ID == id {
			return r, nil
		}
	}
	return automation.Routine{}, os.ErrNotExist
}

// saveRun grava a execução (substitui a de mesmo ID) e poda as antigas.
func (s *AutomationService) saveRun(run automation.Run) {
	_, err := s.runs.Update(func(runs []automation.Run) ([]automation.Run, error) {
		found := false
		for i := range runs {
			if runs[i].ID == run.ID {
				runs[i] = run
				found = true
			} else if run.Status == automation.StatusPending && runs[i].RoutineID == run.RoutineID && runs[i].Status == automation.StatusPending {
				runs[i].Status = automation.StatusCanceled // a nova revisão substitui a antiga
			}
		}
		if !found {
			runs = append(runs, run)
		}
		n := 0
		for _, r := range runs {
			if r.RoutineID == run.RoutineID {
				n++
			}
		}
		if n <= automation.MaxRunsKept {
			return runs, nil
		}
		out := runs[:0]
		for _, r := range runs { // as mais antigas desta rotina saem (pendente fica)
			if r.RoutineID == run.RoutineID && n > automation.MaxRunsKept && r.Status != automation.StatusPending && r.ID != run.ID {
				n--
				continue
			}
			out = append(out, r)
		}
		return out, nil
	})
	if err != nil {
		s.log.Warn("automação: gravar execução", "err", err)
	}
}

// ---- execução ----

func routineLabel(r automation.Routine, summary string) string {
	return "Rotina " + r.Name + ": " + summary
}

func (s *AutomationService) execute(ctx context.Context, r automation.Routine, run *automation.Run) {
	fail := func(err error) {
		if ctx.Err() != nil {
			run.Status = automation.StatusCanceled
			return
		}
		run.Status = automation.StatusFailed
		run.ErrorCode = string(domain.CodeOf(err))
		run.Error = err.Error()
		var de *domain.Error
		if errors.As(err, &de) {
			if reason := de.Details["reason"]; reason != "" {
				run.ErrorCode = reason
			}
		}
	}
	if err := s.checkConns(r); err != nil {
		fail(err)
		return
	}
	for _, id := range []string{r.ConnID, r.TargetConnID} {
		if id == "" {
			continue
		}
		if err := s.deps.Ensure(ctx, id); err != nil {
			fail(err)
			return
		}
	}
	at := s.now()
	path := ""
	if automation.NeedsFolder(r) {
		if err := os.MkdirAll(r.Folder, 0o700); err != nil {
			fail(domain.Wrap(domain.CodeInternal, "criar a pasta de destino", err))
			return
		}
		path = filepath.Join(r.Folder, automation.FileName(r, at))
	}
	switch r.Kind {
	case automation.KindExport:
		res, err := s.deps.Export(ctx, r.ConnID, []batch.Source{{ID: r.PrefixID, IsDir: true}}, r.Format, path)
		if err != nil {
			fail(err)
			return
		}
		run.Keys, run.File, run.Status = res.Keys, path, automation.StatusOK
		run.Summary = sideLabel(r.PrefixID)
	case automation.KindBackup:
		n, err := s.deps.Backup(ctx, path)
		if err != nil {
			fail(err)
			return
		}
		run.Keys, run.File, run.Status = n, path, automation.StatusOK
	case automation.KindCompare:
		id, c, err := s.compare(ctx, r)
		if err != nil {
			fail(err)
			return
		}
		defer DiscardDiff(s.deps.Diff, id)
		run.Identical, run.Different, run.OnlySource, run.OnlyTarget = c.Identical, c.Different, c.OnlySource, c.OnlyTarget
		run.Summary = sideLabel(r.PrefixID) + " ↔ " + sideLabel(r.TargetPrefixID)
		if path != "" {
			if _, err := s.deps.Diff.Export(ctx, id, path, r.Format, true); err != nil {
				fail(err)
				return
			}
			run.File = path
		}
		run.Status = automation.StatusOK
	case automation.KindSync:
		s.sync(ctx, r, run, fail)
	}
	if run.Status == automation.StatusOK && run.File != "" && r.KeepFiles > 0 {
		if _, err := automation.Prune(r, r.KeepFiles); err != nil {
			s.log.Warn("automação: apagar arquivos antigos", "routine", r.ID, "err", err)
		}
	}
}

func sideLabel(prefixID string) string {
	p, err := explorer.FromID(prefixID)
	if err != nil {
		return "?"
	}
	d, _ := explorer.Display(p)
	if d == "" {
		return "/"
	}
	return d
}

// compare roda a comparação origem × destino e espera o fim.
func (s *AutomationService) compare(ctx context.Context, r automation.Routine) (string, diffCounts, error) {
	st, err := StartBackgroundDiff(s.deps.Diff, DiffRequest{Sides: []DiffSide{{ConnID: r.ConnID, PrefixID: r.PrefixID}, {ConnID: r.TargetConnID, PrefixID: r.TargetPrefixID}}})
	if err != nil {
		return "", diffCounts{}, err
	}
	t := time.NewTicker(diffPoll)
	defer t.Stop()
	for {
		status, err := s.deps.Diff.Status(ctx, st.DiffID)
		if err != nil {
			return "", diffCounts{}, err
		}
		switch status.Update.State {
		case "done":
			c := status.Update.Progress.Counts
			return st.DiffID, diffCounts{c.Identical, c.Different, c.OnlySource, c.OnlyTarget}, nil
		case "error", "canceled":
			DiscardDiff(s.deps.Diff, st.DiffID)
			code := domain.Code(status.Update.Error)
			if code == "" {
				code = domain.CodeInternal
			}
			return "", diffCounts{}, domain.NewError(code, "comparação: "+status.Update.Message)
		}
		select {
		case <-ctx.Done():
			DiscardDiff(s.deps.Diff, st.DiffID)
			return "", diffCounts{}, ctx.Err()
		case <-t.C:
		}
	}
}

type diffCounts struct{ Identical, Different, OnlySource, OnlyTarget int }

// planSync compara e monta o plano (guardado no BatchService).
func (s *AutomationService) planSync(ctx context.Context, r automation.Routine) (Preview, diffCounts, error) {
	for _, id := range []string{r.ConnID, r.TargetConnID} {
		if err := s.deps.Ensure(ctx, id); err != nil {
			return Preview{}, diffCounts{}, err
		}
	}
	id, c, err := s.compare(ctx, r)
	if err != nil {
		return Preview{}, c, err
	}
	defer DiscardDiff(s.deps.Diff, id)
	pv, err := s.deps.Diff.PlanSync(ctx, SyncRequest{DiffID: id, Target: 1, Options: batch.Options{DeleteExtra: r.DeleteExtra}})
	return pv, c, err
}

func (s *AutomationService) sync(ctx context.Context, r automation.Routine, run *automation.Run, fail func(error)) {
	run.Summary = sideLabel(r.PrefixID) + " → " + sideLabel(r.TargetPrefixID)
	pv, c, err := s.planSync(ctx, r)
	run.Identical, run.Different, run.OnlySource, run.OnlyTarget = c.Identical, c.Different, c.OnlySource, c.OnlyTarget
	if err != nil {
		fail(err)
		return
	}
	run.Changes = pv.Counts.Create + pv.Counts.Update + pv.Counts.Delete
	run.Skipped = pv.Counts.Skip
	if run.Changes == 0 {
		s.deps.Batch.Discard(ctx, pv.PlanID)
		run.Status = automation.StatusOK // nada a sincronizar
		return
	}
	tgt, err := s.deps.Conn(r.TargetConnID)
	if err != nil {
		s.deps.Batch.Discard(ctx, pv.PlanID)
		fail(autoInvalid("auto_conn_missing"))
		return
	}
	if !r.NoConfirm || tgt.Environment == domain.EnvProd || tgt.ReadOnly {
		// a prévia é refeita quando o usuário abrir (vale o estado de então)
		s.deps.Batch.Discard(ctx, pv.PlanID)
		run.Status = automation.StatusPending
		return
	}
	RelabelPlan(s.deps.Batch, pv.PlanID, routineLabel(r, pv.Summary))
	rep, err := s.deps.Batch.Apply(ctx, pv.PlanID, tgt.Name)
	if err != nil {
		fail(err)
		return
	}
	run.Done, run.Failed, run.Skipped, run.OperationID = rep.Done, rep.Failed, rep.Skipped, rep.OperationID
	run.Status = automation.StatusOK
	if rep.Failed > 0 || rep.Canceled {
		run.Status = automation.StatusFailed
		run.ErrorCode = "auto_sync_partial"
	}
}
