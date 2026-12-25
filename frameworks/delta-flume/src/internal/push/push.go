// Package push tells the user on their devices what waits for them, and takes
// it back when it no longer does.
package push

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jonaswahringer/delta-flume/src/internal/access"
	"github.com/jonaswahringer/delta-flume/src/internal/unit"
)

// Message is what a device shows.
type Message struct {
	// ID names the message. A later one with the same ID takes its place on
	// the device. Everyone on the way there can read it, unlike the rest.
	ID          string
	Title, Body string
	// URL is what opens when the message is tapped. It can be empty.
	URL string
	// Loud messages make a sound, because someone waits for the user.
	Loud bool
}

// Device is one device of the user's that gets every message.
type Device struct {
	Name string
	// Address is where the push service takes messages for the device. It is a
	// secret: whoever has it can send messages there.
	Address string
	// Key encrypts the messages. Only the server and the device have it.
	Key string
}

var (
	// ErrTaken: there is a device with this name already.
	ErrTaken = errors.New("there is already a device with this name")
	// ErrUnknown: no device has this name.
	ErrUnknown = errors.New("there is no such device")
	// ErrAddress: the push service has no such addresses.
	ErrAddress = errors.New("that is not an address of a device")
	// ErrNone: there is no device to send anything to.
	ErrNone = errors.New("there is no device yet; add one with: delta-flume push add")
)

// Service brings messages to devices. See bark.Bark.
type Service interface {
	// Check says whether a device's address can be one, and wraps ErrAddress.
	Check(address string) error
	Send(ctx context.Context, to Device, m Message) error
}

// Sent is the newest message with its ID that the devices have got.
type Sent struct {
	ID string
	// About is what the message was about, such as "lodash (tiro)".
	About string
	// Mark changes with the content.
	Mark string
	// Open is true while the message says that something waits.
	Open bool
	At   time.Time
}

// Store keeps the devices and what was sent. See store.DB.
type Store interface {
	Units(ctx context.Context, statuses ...unit.Status) ([]unit.Unit, error)
	LandedSince(ctx context.Context, since time.Time) ([]unit.Unit, error)
	AddDevice(ctx context.Context, d Device) error
	RemoveDevice(ctx context.Context, name string) error
	Devices(ctx context.Context) ([]Device, error)
	SaveSent(ctx context.Context, s Sent) error
	AllSent(ctx context.Context) ([]Sent, error)
}

// Pusher keeps the user's devices up to date.
type Pusher struct {
	Store   Store
	Service Service
	Log     *slog.Logger
	Now     func() time.Time
}

// keyLength is that of a key for AES-256, in characters that a person can copy.
const keyLength = 32

// Add lets a device get messages, and returns it with its new key.
func (p *Pusher) Add(ctx context.Context, name, address string) (Device, error) {
	if err := access.CheckName(name); err != nil {
		return Device{}, err
	}
	if err := p.Service.Check(address); err != nil {
		return Device{}, err
	}
	d := Device{Name: name, Address: address, Key: (rand.Text() + rand.Text())[:keyLength]}
	return d, p.Store.AddDevice(ctx, d)
}

// Test sends every device a message, and fails when one does not get it.
func (p *Pusher) Test(ctx context.Context) error {
	devices, err := p.Store.Devices(ctx)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		return ErrNone
	}
	var failed []error
	for _, d := range devices {
		err := p.Service.Send(ctx, d, Message{ID: "test", Title: "It works", Body: "delta-flume can reach " + d.Name + ".", Loud: true})
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", d.Name, err))
		}
	}
	return errors.Join(failed...)
}

// Keep brings the devices up to date until ctx ends. It compares what they
// should show with what was sent last, so nothing is lost while the server or
// the push service is away, and nothing comes twice.
func (p *Pusher) Keep(ctx context.Context, every time.Duration) {
	works := true
	for {
		err := p.round(ctx)
		if works != (err == nil) && ctx.Err() == nil {
			works = err == nil
			if works {
				p.Log.Info("messages get through again")
			} else {
				p.Log.Warn("cannot send a message; it is tried again", "error", err)
			}
		}
		pause := every
		if err != nil {
			pause = 10 * every
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// recent is how long a finished unit is still news.
const recent = 7 * 24 * time.Hour

func (p *Pusher) round(ctx context.Context) error {
	devices, err := p.Store.Devices(ctx)
	if err != nil || len(devices) == 0 {
		return err
	}
	units, err := p.Store.Units(ctx, unit.Unfinished...)
	if err != nil {
		return err
	}
	landed, err := p.Store.LandedSince(ctx, p.Now().Add(-recent))
	if err != nil {
		return err
	}
	all, err := p.Store.AllSent(ctx)
	if err != nil {
		return err
	}
	last := map[string]Sent{}
	for _, s := range all {
		last[s.ID] = s
	}
	wanted := map[string]bool{}
	for _, u := range append(units, landed...) {
		about, m := news(u)
		if m == nil {
			continue
		}
		wanted[m.ID] = true
		if last[m.ID].Mark == mark(*m) {
			continue
		}
		if err := p.send(ctx, devices, *m, Sent{ID: m.ID, About: about, Mark: mark(*m), Open: m.Loud, At: p.Now()}); err != nil {
			return err
		}
	}
	for _, s := range all {
		if !s.Open || wanted[s.ID] {
			continue
		}
		s.Mark, s.Open, s.At = "", false, p.Now()
		if err := p.send(ctx, devices, handled(s), s); err != nil {
			return err
		}
	}
	return nil
}

// send counts as done when one device got the message. Another one that is
// broken or gone must not make the rest ring again and again.
func (p *Pusher) send(ctx context.Context, devices []Device, m Message, s Sent) error {
	var failed []error
	for _, d := range devices {
		if err := p.Service.Send(ctx, d, m); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", d.Name, err))
		}
	}
	if len(failed) == len(devices) {
		return errors.Join(failed...)
	}
	if len(failed) > 0 {
		p.Log.Warn("not every device got a message", "message", m.Title, "error", errors.Join(failed...))
	}
	return p.Store.SaveSent(ctx, s)
}
