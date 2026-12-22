package binding

import "testing"

func TestBindingLifecycle(t *testing.T) {
	r := New()
	if _, ok := r.Chat("user"); ok {
		t.Fatal("unexpected binding")
	}
	r.Bind("user", "1001")
	chat, ok := r.Chat("user")
	if !ok || chat != "1001" {
		t.Fatalf("got %q,%v", chat, ok)
	}
	r.Bind("user", "2002")
	if chat, _ := r.Chat("user"); chat != "2002" {
		t.Fatalf("rebind failed: %q", chat)
	}
}

func TestSentTracking(t *testing.T) {
	r := New()
	if r.Sent("e1") {
		t.Fatal("event should not be sent yet")
	}
	r.MarkSent("e1")
	if !r.Sent("e1") {
		t.Fatal("event should be marked sent")
	}
}
