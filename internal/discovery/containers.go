// Package discovery encontra instâncias etcd em contêineres locais pela API
// do Docker (ou do Podman, compatível) no socket Unix. Só lê: lista
// contêineres e portas publicadas para sugerir endpoints.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"etcdstudio/internal/domain"
)

// Container é uma instância etcd encontrada.
type Container struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Image     string   `json:"image"`
	State     string   `json:"state"`
	Runtime   string   `json:"runtime"`   // docker | podman
	Endpoints []string `json:"endpoints"` // host:porta publicados para a 2379
}

// Sockets devolve os sockets candidatos, na ordem de preferência.
func Sockets(getenv func(string) string) []string {
	var out []string
	if h := getenv("DOCKER_HOST"); strings.HasPrefix(h, "unix://") {
		out = append(out, strings.TrimPrefix(h, "unix://"))
	}
	out = append(out, "/var/run/docker.sock")
	if home := getenv("HOME"); home != "" {
		out = append(out, filepath.Join(home, ".docker", "run", "docker.sock")) // Docker Desktop (macOS/Linux)
	}
	if xdg := getenv("XDG_RUNTIME_DIR"); xdg != "" {
		out = append(out, filepath.Join(xdg, "podman", "podman.sock"), filepath.Join(xdg, "docker.sock"))
	}
	return out
}

// Find lista contêineres etcd em todos os sockets acessíveis.
func Find(ctx context.Context, sockets []string) ([]Container, error) {
	if runtime.GOOS == "windows" {
		return nil, domain.NewError(domain.CodeInvalidArgument, "descoberta de contêineres ainda não suportada no Windows; informe o endpoint")
	}
	var all []Container
	seen := map[string]bool{}
	reached := false
	for _, sock := range sockets {
		if _, err := os.Stat(sock); err != nil {
			continue
		}
		list, rt, err := listSocket(ctx, sock)
		if err != nil {
			continue
		}
		reached = true
		for _, c := range list {
			if !seen[c.ID] {
				seen[c.ID] = true
				c.Runtime = rt
				all = append(all, c)
			}
		}
	}
	if !reached {
		return nil, domain.NewError(domain.CodeNotFound, "nenhum Docker ou Podman acessível neste usuário")
	}
	sort.Slice(all, func(i, j int) bool { return all[i].Name < all[j].Name })
	return all, nil
}

type apiContainer struct {
	ID     string            `json:"Id"`
	Names  []string          `json:"Names"`
	Image  string            `json:"Image"`
	State  string            `json:"State"`
	Ports  []apiPort         `json:"Ports"`
	Labels map[string]string `json:"Labels"`
}

type apiPort struct {
	IP          string `json:"IP"`
	PrivatePort int    `json:"PrivatePort"`
	PublicPort  int    `json:"PublicPort"`
	Type        string `json:"Type"`
}

func listSocket(ctx context.Context, sock string) ([]Container, string, error) {
	client := &http.Client{
		Timeout: 3 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", sock)
		}},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local/containers/json", nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("API respondeu %d", resp.StatusCode)
	}
	rt := "docker"
	if strings.Contains(strings.ToLower(resp.Header.Get("Server")), "libpod") || strings.Contains(sock, "podman") {
		rt = "podman"
	}
	var list []apiContainer
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		return nil, "", err
	}
	var out []Container
	for _, c := range list {
		if !looksLikeEtcd(c) {
			continue
		}
		out = append(out, Container{ID: shortID(c.ID), Name: name(c), Image: c.Image, State: c.State, Endpoints: endpoints(c)})
	}
	return out, rt, nil
}

// looksLikeEtcd: imagem com "etcd" no nome, ou porta interna 2379 exposta.
func looksLikeEtcd(c apiContainer) bool {
	if strings.Contains(strings.ToLower(c.Image), "etcd") {
		return true
	}
	for _, p := range c.Ports {
		if p.PrivatePort == 2379 {
			return true
		}
	}
	return false
}

func endpoints(c apiContainer) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range c.Ports {
		if p.PrivatePort != 2379 || p.PublicPort == 0 || p.Type != "tcp" {
			continue
		}
		host := p.IP
		if host == "" || host == "0.0.0.0" || host == "::" {
			host = "localhost"
		}
		ep := net.JoinHostPort(host, fmt.Sprint(p.PublicPort))
		if !seen[ep] {
			seen[ep] = true
			out = append(out, ep)
		}
	}
	sort.Strings(out)
	return out
}

func name(c apiContainer) string {
	if len(c.Names) > 0 {
		return strings.TrimPrefix(c.Names[0], "/")
	}
	return shortID(c.ID)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}
