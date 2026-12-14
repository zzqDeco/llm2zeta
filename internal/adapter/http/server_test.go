package httpadapter_test

import (
	"testing"
	"time"

	httpadapter "github.com/zzqDeco/llm2zeta/internal/adapter/http"
)

func TestServerWriteTimeoutScaling(t *testing.T) {
	s1 := httpadapter.NewServer("127.0.0.1:0", nil, time.Second, 15*time.Second)
	if s1.WriteTimeout() != httpadapter.DefaultWriteTimeout {
		t.Fatalf("expected default floor %v, got %v", httpadapter.DefaultWriteTimeout, s1.WriteTimeout())
	}

	s2 := httpadapter.NewServer("127.0.0.1:0", nil, time.Second, 105*time.Second)
	if s2.WriteTimeout() != 105*time.Second {
		t.Fatalf("expected custom write timeout 105s, got %v", s2.WriteTimeout())
	}
}
