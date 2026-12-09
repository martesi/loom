package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestListDirectoryContextCancelsWaitingForCatalog(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, filepath.Join(root, "new.png"))
	repo, err := Bootstrap(root)
	if err != nil {
		t.Fatal(err)
	}
	defer repo.Close()
	repo.DB.SetMaxOpenConns(1)
	occupied, err := repo.DB.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := repo.ListDirectoryContext(ctx, "")
		result <- err
	}()
	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("discovery returned %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("directory discovery did not stop while the connection was occupied")
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	if count, err := repo.ImageCount(); err != nil || count != 0 {
		t.Fatalf("canceled discovery count=%d, error=%v; want no writes", count, err)
	}
}
