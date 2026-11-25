package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

func TestMarshalErrorDomain(t *testing.T) {
	err := fmt.Errorf("salvar: %w", Wrap(CodeInvalidArgument, "tema inválido", errors.New("x")))
	var got map[string]any
	if e := json.Unmarshal(MarshalError(err), &got); e != nil {
		t.Fatal(e)
	}
	if got["code"] != string(CodeInvalidArgument) {
		t.Fatalf("code = %v", got["code"])
	}
}

func TestMarshalErrorPlain(t *testing.T) {
	var got map[string]any
	if e := json.Unmarshal(MarshalError(errors.New("boom")), &got); e != nil {
		t.Fatal(e)
	}
	if got["code"] != string(CodeInternal) || got["message"] == "" {
		t.Fatalf("got %v", got)
	}
}

func TestCodeOf(t *testing.T) {
	if CodeOf(errors.New("x")) != CodeInternal {
		t.Fatal("plain error must be internal")
	}
	if CodeOf(NewError(CodeNotFound, "x")) != CodeNotFound {
		t.Fatal("code lost")
	}
}
