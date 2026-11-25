package etcdtest

import (
	"context"
	"testing"
	"time"
)

func TestStartPutGet(t *testing.T) {
	s := Start(t)
	c := s.Client(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := c.Put(ctx, "/app/config", `{"ok":true}`); err != nil {
		t.Fatal(err)
	}
	r, err := c.Get(ctx, "/app/config")
	if err != nil || len(r.Kvs) != 1 || string(r.Kvs[0].Value) != `{"ok":true}` {
		t.Fatalf("get: %v %+v", err, r)
	}
}
