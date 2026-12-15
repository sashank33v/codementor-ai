package execution

import (
	"context"
	"errors"
	"testing"
)

func TestOnlineSharedCapacity(t *testing.T) {
	c := testOnline(t, 200, onlineOK)
	c.slots <- struct{}{}
	c.slots <- struct{}{}
	if _, e := c.Execute(context.Background(), onlineTestReq()); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	if c.used != 0 {
		t.Fatal("rejected call consumed quota")
	}
	<-c.slots
	if _, e := c.Execute(context.Background(), onlineTestReq()); e != nil {
		t.Fatal(e)
	}
	<-c.slots
	if len(c.slots) != 0 || c.used != 1 {
		t.Fatal("capacity or quota not released correctly")
	}
}
