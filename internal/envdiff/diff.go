// Package envdiff compara pastas entre ambientes (PLAN §3.6): cada lado é
// lido em páginas, em ordem de chave, numa revisão fixa, e os lados são
// juntados como listas ordenadas (memória constante na leitura). Só chave +
// SHA-256 do valor entram na comparação; valores só são lidos de novo quando
// o usuário abre uma diferença.
package envdiff

import (
	"context"
	"encoding/hex"
	"math"
)

// Situação da linha (chave) em relação ao primeiro lado (origem).
const (
	StatusIdentical  = "identical"  // em todos os lados, iguais
	StatusDifferent  = "different"  // em todos os lados, algum valor diferente
	StatusOnlySource = "onlySource" // na origem, falta em algum destino
	StatusOnlyTarget = "onlyTarget" // falta na origem, existe em algum destino
)

// Situação de cada célula (lado) em relação à origem.
const (
	CellBase    = "base"    // a própria origem
	CellSame    = "same"    // igual à origem
	CellDiffers = "differs" // diferente da origem
	CellMissing = "missing" // não existe neste lado
	CellOnly    = "only"    // existe aqui e não na origem
)

// Cell é um lado de uma linha (sem valor).
type Cell struct {
	State       string `json:"state"`
	ModRevision int64  `json:"modRevision"`
	Version     int64  `json:"version"`
	Size        int    `json:"size"`
	Hash        string `json:"hash,omitempty"` // primeiros 16 hex do SHA-256
}

// Row é uma chave comparada. Guardada compacta (até centenas de milhares
// por comparação): situação em código e células de tamanho fixo; Status() e
// Cells() expandem para a forma exibida.
type Row struct {
	Rel string // chave relativa (bytes crus)
	// Ignored: os bytes diferem, mas os valores são iguais sem os campos
	// ignorados (a linha conta como idêntica).
	Ignored bool
	status  uint8
	cells   []cell
}

// cell: 32 bytes por lado (a Cell exibida tem textos e passa de 80).
type cell struct {
	modRevision int64
	version     int64
	size        int32
	state       uint8
	hash        [8]byte
}

var statusNames = [...]string{StatusIdentical, StatusDifferent, StatusOnlySource, StatusOnlyTarget}

var cellNames = [...]string{CellBase, CellSame, CellDiffers, CellMissing, CellOnly}

const (
	stIdentical uint8 = iota
	stDifferent
	stOnlySource
	stOnlyTarget
)

const (
	cBase uint8 = iota
	cSame
	cDiffers
	cMissing
	cOnly
)

// Status é a situação da linha (Status*).
func (r Row) Status() string { return statusNames[r.status] }

// Present: a chave existe no lado i.
func (r Row) Present(i int) bool { return r.cells[i].state != cMissing }

// ModRevision do lado i (0 se ausente ou arquivo sem revisão).
func (r Row) ModRevision(i int) int64 { return r.cells[i].modRevision }

// Size do valor no lado i (0 se ausente).
func (r Row) Size(i int) int { return int(r.cells[i].size) }

// SameBytes: os lados i e j têm o mesmo valor byte a byte (pelo hash; os
// dois presentes).
func (r Row) SameBytes(i, j int) bool {
	a, b := r.cells[i], r.cells[j]
	return a.state != cMissing && b.state != cMissing && a.hash == b.hash
}

// Cells expande as células para exibição.
func (r Row) Cells() []Cell {
	out := make([]Cell, len(r.cells))
	for i, c := range r.cells {
		out[i] = Cell{State: cellNames[c.state]}
		if c.state != cMissing {
			out[i].ModRevision, out[i].Version, out[i].Size = c.modRevision, c.version, int(c.size)
			out[i].Hash = hex.EncodeToString(c.hash[:])
		}
	}
	return out
}

// Counts são os totais por situação.
type Counts struct {
	Identical  int `json:"identical"`
	Different  int `json:"different"`
	OnlySource int `json:"onlySource"`
	OnlyTarget int `json:"onlyTarget"`
	Ignored    int `json:"ignored"` // idênticas só por causa dos campos ignorados
}

// Progress é o andamento da comparação.
type Progress struct {
	Scanned   []int   `json:"scanned"`   // chaves lidas por lado
	Revisions []int64 `json:"revisions"` // revisão lida por lado (0 = arquivo)
	Counts    Counts  `json:"counts"`
	// Truncated: linhas além dos tetos foram contadas mas não guardadas.
	Truncated bool `json:"truncated"`
}

// Tetos de linhas guardadas (o resto só conta). As idênticas são as que
// menos interessam: teto menor.
const (
	MaxChangedRows   = 500_000
	MaxIdenticalRows = 200_000
	progressEvery    = 500 // linhas entre avisos de andamento
)

// Result é o resultado guardado no backend.
type Result struct {
	Rows     []Row
	Progress Progress
}

// Run compara os lados (o primeiro é a origem). onProgress é chamado a cada
// algumas centenas de linhas e no fim.
func Run(ctx context.Context, sides []Source, onProgress func(Progress)) (*Result, error) {
	n := len(sides)
	res := &Result{Progress: Progress{Scanned: make([]int, n), Revisions: make([]int64, n)}}
	heads := make([]Item, n)
	live := make([]bool, n)
	advance := func(i int) error {
		it, ok, err := sides[i].Next(ctx)
		if err != nil {
			return err
		}
		heads[i], live[i] = it, ok
		if ok {
			res.Progress.Scanned[i]++
		}
		return nil
	}
	for i := range sides {
		if err := advance(i); err != nil {
			return res, err
		}
	}
	revs := func() {
		for i, s := range sides {
			res.Progress.Revisions[i] = s.Revision()
		}
	}
	revs()
	p := &res.Progress
	rows := 0
	for {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		// menor chave entre os lados que ainda têm itens
		lo, found := "", false
		for i := range sides {
			if live[i] && (!found || heads[i].Rel < lo) {
				lo, found = heads[i].Rel, true
			}
		}
		if !found {
			break
		}
		row := classify(heads, live, lo)
		switch row.status {
		case stIdentical:
			p.Counts.Identical++
			if row.Ignored {
				p.Counts.Ignored++
			}
		case stDifferent:
			p.Counts.Different++
		case stOnlySource:
			p.Counts.OnlySource++
		case stOnlyTarget:
			p.Counts.OnlyTarget++
		}
		if keep(row.status, p.Counts) {
			res.Rows = append(res.Rows, row)
		} else {
			p.Truncated = true
		}
		for i := range sides {
			if live[i] && heads[i].Rel == lo {
				if err := advance(i); err != nil {
					return res, err
				}
			}
		}
		rows++
		if rows%progressEvery == 0 && onProgress != nil {
			revs()
			onProgress(snapshot(*p))
		}
	}
	revs()
	if onProgress != nil {
		onProgress(snapshot(*p))
	}
	return res, nil
}

func keep(status uint8, c Counts) bool {
	if status == stIdentical {
		return c.Identical <= MaxIdenticalRows
	}
	return c.Different+c.OnlySource+c.OnlyTarget <= MaxChangedRows
}

func snapshot(p Progress) Progress {
	p.Scanned = append([]int(nil), p.Scanned...)
	p.Revisions = append([]int64(nil), p.Revisions...)
	return p
}

// classify monta a linha da chave `rel` com os lados que a têm.
func classify(heads []Item, live []bool, rel string) Row {
	row := Row{Rel: rel, cells: make([]cell, len(heads))}
	has := func(i int) bool { return live[i] && heads[i].Rel == rel }
	base := has(0)
	allPresent, allRaw, allNorm := true, true, true
	for i := range heads {
		c := &row.cells[i]
		if !has(i) {
			c.state = cMissing
			allPresent = false
			continue
		}
		it := heads[i]
		c.modRevision, c.version, c.size = it.ModRevision, it.Version, int32(min(it.Size, math.MaxInt32))
		copy(c.hash[:], it.Hash[:8])
		switch {
		case i == 0:
			c.state = cBase
		case !base:
			c.state = cOnly
		default:
			b := heads[0]
			sameRaw := it.Hash == b.Hash
			sameNorm := sameRaw || (it.HasNorm && b.HasNorm && it.Norm == b.Norm)
			if !sameRaw {
				allRaw = false
			}
			if !sameNorm {
				allNorm = false
				c.state = cDiffers
			} else {
				c.state = cSame
			}
		}
	}
	switch {
	case !base:
		row.status = stOnlyTarget
	case !allPresent:
		row.status = stOnlySource
	case allNorm:
		row.status = stIdentical
		row.Ignored = !allRaw
	default:
		row.status = stDifferent
	}
	return row
}
