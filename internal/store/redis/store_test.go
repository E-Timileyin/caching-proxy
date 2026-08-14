package redis

import "testing"

func TestStore_GetSetDelete(t *testing.T) {
	t.Skip("Redis store tests not implemented yet")
}

func TestStore_TTLExpiration(t *testing.T) {
	t.Skip("TTL expiration test not implemented yet")
}

func TestStore_NotFound(t *testing.T) {
	t.Skip("Not found test not implemented yet")
}

func TestNewClientAppliesConnectionSettings(t *testing.T) {
	store := NewClient("cache:6379", 2, "secret")
	defer store.Close()

	opts := store.client.Options()

	if opts.Addr != "cache:6379" {
		t.Fatalf("Addr = %q, want %q", opts.Addr, "cache:6379")
	}

	if opts.DB != 2 {
		t.Fatalf("DB = %d, want %d", opts.DB, 2)
	}

	if opts.Password != "secret" {
		t.Fatalf("Password = %q, want %q", opts.Password, "secret")
	}
}
