package security

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"traffic-coursework/internal/domain"
)

func TestBcryptHasher(t *testing.T) {
	hasher := NewBcryptHasher(bcrypt.MinCost)

	hash1, err := hasher.Hash("SuperSecret123!")
	if err != nil {
		t.Fatalf("Hash() error = %v", err)
	}
	hash2, err := hasher.Hash("SuperSecret123!")
	if err != nil {
		t.Fatalf("second Hash() error = %v", err)
	}

	if hash1 == hash2 {
		t.Fatal("expected different hashes for the same password due to unique salts")
	}
	if !hasher.Verify(hash1, "SuperSecret123!") {
		t.Error("Verify() = false for valid password")
	}
	if !hasher.Verify(hash2, "SuperSecret123!") {
		t.Error("Verify() = false for valid password on second hash")
	}
	if hasher.Verify(hash1, "WrongPassword") {
		t.Error("Verify() = true for invalid password")
	}
	if hasher.Verify("", "SuperSecret123!") {
		t.Error("Verify() = true for empty hash")
	}
	if _, emptyErr := hasher.Hash("   "); !errors.Is(emptyErr, domain.ErrInvalidInput) {
		t.Errorf("Hash(empty) error = %v, want domain.ErrInvalidInput", emptyErr)
	}
}

func TestSessionManagerLifecycle(t *testing.T) {
	mgr := NewSessionManager(time.Minute)

	sess, err := mgr.Create("u-1", "admin", domain.RoleAdmin)
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if len(sess.Token) != tokenByteLength*2 {
		t.Fatalf("token length = %d, want %d", len(sess.Token), tokenByteLength*2)
	}

	got, ok := mgr.Get(sess.Token)
	if !ok {
		t.Fatal("Get() returned false for active session")
	}
	if got.UserID != "u-1" || got.Username != "admin" || got.Role != domain.RoleAdmin {
		t.Errorf("unexpected session payload: %+v", got)
	}

	mgr.Delete(sess.Token)
	if _, exists := mgr.Get(sess.Token); exists {
		t.Fatal("Get() returned true after Delete()")
	}
}

func TestSessionManagerTTLExpiration(t *testing.T) {
	mgr := NewSessionManager(25 * time.Millisecond)

	sess1, err := mgr.Create("u-1", "op1", domain.RoleOperator)
	if err != nil {
		t.Fatalf("Create(sess1) error = %v", err)
	}
	sess2, err := mgr.Create("u-2", "op2", domain.RoleOperator)
	if err != nil {
		t.Fatalf("Create(sess2) error = %v", err)
	}

	time.Sleep(40 * time.Millisecond)

	// Ленивая очистка при обращении.
	if _, ok := mgr.Get(sess1.Token); ok {
		t.Fatal("expected sess1 to be expired")
	}

	// Явная очистка оставшихся просроченных сессий.
	if removed := mgr.Cleanup(); removed != 1 {
		t.Errorf("Cleanup() removed %d sessions, want 1", removed)
	}
	if _, ok := mgr.Get(sess2.Token); ok {
		t.Fatal("expected sess2 to be removed by Cleanup()")
	}
}

func TestSessionManagerConcurrentAccess(t *testing.T) {
	mgr := NewSessionManager(time.Minute)
	const goroutines = 64

	var wg sync.WaitGroup
	wg.Add(goroutines)
	errCh := make(chan error, goroutines)

	for i := range goroutines {
		go func(id int) {
			defer wg.Done()

			sess, err := mgr.Create(
				fmt.Sprintf("user-%d", id),
				fmt.Sprintf("login-%d", id),
				domain.RoleOperator,
			)
			if err != nil {
				errCh <- err
				return
			}

			if _, ok := mgr.Get(sess.Token); !ok {
				errCh <- fmt.Errorf("session %s not found immediately after Create", sess.Token)
				return
			}

			if id%3 == 0 {
				mgr.Cleanup()
			}
			mgr.Delete(sess.Token)
		}(i)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent session error: %v", err)
	}
}
