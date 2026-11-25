package etcd

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go.etcd.io/etcd/api/v3/v3rpc/rpctypes"
	clientv3 "go.etcd.io/etcd/client/v3"

	"etcdstudio/internal/domain"
)

// Member é um membro do cluster.
type Member struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	ClientURLs []string `json:"clientUrls"`
	IsLearner  bool     `json:"isLearner"`
	IsLeader   bool     `json:"isLeader"`
}

// EndpointHealth é o resultado do teste de um endpoint.
type EndpointHealth struct {
	Endpoint  string `json:"endpoint"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latencyMs"`
	ErrorCode string `json:"errorCode,omitempty"`
	Error     string `json:"error,omitempty"`
}

// ClusterInfo resume o cluster para a barra de status e a visão geral.
type ClusterInfo struct {
	Endpoint    string           `json:"endpoint"` // endpoint que respondeu
	Version     string           `json:"version"`
	ClusterID   string           `json:"clusterId"`
	MemberID    string           `json:"memberId"`
	LeaderID    string           `json:"leaderId"`
	LeaderName  string           `json:"leaderName"`
	Revision    int64            `json:"revision"`
	RaftTerm    uint64           `json:"raftTerm"`
	DBSize      int64            `json:"dbSize"`
	DBSizeInUse int64            `json:"dbSizeInUse"`
	Members     []Member         `json:"members"`
	Endpoints   []EndpointHealth `json:"endpoints"`
}

func hexID(id uint64) string { return fmt.Sprintf("%x", id) }

// Inspect consulta status de cada endpoint (em paralelo), membros e verifica
// a autenticação. unreachable traz endpoints que já falharam na sondagem de
// transporte: não são consultados (o gRPC esperaria o timeout inteiro).
// Falha só se nenhum endpoint responder.
func Inspect(ctx context.Context, cli *clientv3.Client, reqTimeout time.Duration, unreachable map[string]error) (ClusterInfo, error) {
	var info ClusterInfo
	var firstErr error
	eps := cli.Endpoints()
	type result struct {
		st  *clientv3.StatusResponse
		err error
		ms  int64
	}
	results := make([]result, len(eps))
	var wg sync.WaitGroup
	for i, ep := range eps {
		if err := unreachable[ep]; err != nil {
			results[i] = result{err: err}
			continue
		}
		wg.Add(1)
		go func(i int, ep string) {
			defer wg.Done()
			start := time.Now()
			cctx, cancel := context.WithTimeout(ctx, reqTimeout)
			st, err := cli.Status(cctx, ep)
			cancel()
			results[i] = result{st, err, time.Since(start).Milliseconds()}
		}(i, ep)
	}
	wg.Wait()
	for i, ep := range eps {
		st, err := results[i].st, results[i].err
		h := EndpointHealth{Endpoint: ep, LatencyMs: results[i].ms}
		if err != nil {
			ce := classify(err)
			h.ErrorCode, h.Error = string(domain.CodeOf(ce)), err.Error()
			if firstErr == nil {
				firstErr = ce
			}
		} else {
			h.OK = true
			if info.Endpoint == "" {
				info.Endpoint = ep
				info.Version = st.Version
				info.ClusterID = hexID(st.Header.ClusterId)
				info.MemberID = hexID(st.Header.MemberId)
				info.LeaderID = hexID(st.Leader)
				info.Revision = st.Header.Revision
				info.RaftTerm = st.RaftTerm
				info.DBSize = st.DbSize
				info.DBSizeInUse = st.DbSizeInUse
			}
		}
		info.Endpoints = append(info.Endpoints, h)
	}
	if info.Endpoint == "" {
		return info, firstErr
	}
	// Autenticação: o Status não exige token; uma leitura exige. Sem
	// permissão na chave testada ainda prova que o login funcionou.
	cctx, cancel := context.WithTimeout(ctx, reqTimeout)
	_, err := cli.Get(cctx, "\x00", clientv3.WithCountOnly())
	cancel()
	if err != nil && !errors.Is(err, rpctypes.ErrPermissionDenied) {
		return info, classify(err)
	}
	cctx, cancel = context.WithTimeout(ctx, reqTimeout)
	ml, err := cli.MemberList(cctx)
	cancel()
	if err == nil {
		for _, m := range ml.Members {
			mem := Member{ID: hexID(m.ID), Name: m.Name, ClientURLs: m.ClientURLs, IsLearner: m.IsLearner, IsLeader: hexID(m.ID) == info.LeaderID}
			if mem.IsLeader {
				info.LeaderName = m.Name
			}
			info.Members = append(info.Members, mem)
		}
	}
	return info, nil
}
