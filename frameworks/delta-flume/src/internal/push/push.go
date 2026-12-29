// Package push tells the user on their devices what waits for them, and takes
// it back when it no longer does.
package push

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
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
	// Code stands for the device when the app on it registers. It is a secret:
	// whoever has it can lead the messages elsewhere, though not read them.
	Code string
	// Address is where the push service takes messages for the device. It is
	// empty until the app has registered.
	Address string
	// Key encrypts the messages. Only the server and the device have it.
	Key string
	// Tested devices have got a test at some time. The others get nothing yet,
	// because the user first has to give them the key.
	Tested bool
}

var (
	// ErrTaken: there is a device with this name already.
	ErrTaken = errors.New("there is already a device with this name")
	// ErrUnknown: no device has this name.
	ErrUnknown = errors.New("there is no such device")
	// ErrNone: there is no device to send anything to.
	ErrNone = errors.New("there is no device yet; open the inbox on one, and turn on notifications there")
	// ErrAway: no device can reach the server.
	ErrAway = errors.New("your devices cannot reach this server; start it with --url and the address they reach it at")
	// ErrNotYet: the app on the device has not registered.
	ErrNotYet = errors.New("its app has not connected yet")
	// ErrRefused: the push service answers, and does not take this message.
	ErrRefused = errors.New("the push service does not take the message")
	// ErrGone: the push service no longer knows the device's address.
	ErrGone = errors.New("the app is no longer there; open it on the device")
)

// Service brings messages to devices. See bark.Bark.
type Service interface {
	// Setup says how a person sets up the app on a device. The app can reach
	// the server at an address such as https://mini.example.ts.net:7420.
	Setup(server string, d Device) Setup
	// Send wraps ErrRefused when another message may still get through, and
	// ErrGone when none does until the app registers again. No error has
	// anything secret in it.
	Send(ctx context.Context, to Device, m Message) error
}

// AppPath is where the app on a device talks to the server. The device's code
// comes after it, and is all that the app has to show.
const AppPath = "/push/app/"

// Setup is what a person needs to set up the app on a device.
type Setup struct {
	// App is its name, and Get is where to download it.
	App, Get string
	// Link opens the app and adds the server to it. Address is for doing so by
	// hand.
	Link, Address string
	// Where names the place in the app that the settings and the key go to.
	Where    string
	Settings []Setting
	Key      string
	// Connected: the app has registered. Tested: a test got there at some time.
	Connected, Tested bool
}

// Setting is one thing to choose in the app.
type Setting struct{ Name, Value string }

// Sent is the newest message about something that one device has got.
type Sent struct {
	Device string
	// Topic is what the message was about, for the server.
	Topic string
	// About names the topic for a person, such as "lodash (tiro)".
	About string
	// Mark names what the user knows by it, in words that mean nothing. It is
	// empty when nobody knows whether the message got there.
	Mark string
	// Open messages say that something waits, or that it will again.
	Open bool
	At   time.Time
}

// Store keeps the devices and what was sent. See store.DB.
type Store interface {
	Units(ctx context.Context, statuses ...unit.Status) ([]unit.Unit, error)
	UnreadReports(ctx context.Context) ([]unit.Report, error)
	Tokens(ctx context.Context) ([]access.Token, error)
	AddDevice(ctx context.Context, d Device) error
	RemoveDevice(ctx context.Context, name string) error
	Devices(ctx context.Context) ([]Device, error)
	// Register saves the address of the device with this code, or fails with
	// ErrUnknown. A new device takes the place of another one with the address.
	Register(ctx context.Context, code, address string) error
	// Gone forgets a device's address, unless it has another one by now.
	Gone(ctx context.Context, d Device) error
	// Tested marks a device as tested, and clears the marks of what is open
	// there, so all of it is sent again.
	Tested(ctx context.Context, device string) error
	SaveSent(ctx context.Context, s Sent) error
	AllSent(ctx context.Context) ([]Sent, error)
}

// Pusher keeps the user's devices up to date.
type Pusher struct {
	Store   Store
	Service Service
	// Address is where the user's devices reach the server, or empty when they
	// cannot.
	Address string
	// Inbox is where the user decides. The messages link there.
	Inbox Inbox
	Log   *slog.Logger
	Now   func() time.Time

	mu sync.Mutex
	// resting are the devices that something did not get to, and until when
	// they are left alone.
	resting map[string]time.Time
	// unsaved is what was sent and the store did not take.
	unsaved []Sent
}

// Inbox gives the addresses that messages link to. They are empty when the
// devices cannot reach the inbox. See inbox.Inbox.
type Inbox interface {
	Unit(key unit.Key) string
	Report(id string) string
	Home() string
}

// keyLength is that of a key for AES-256, in characters that a person can copy.
const keyLength = 32

// Add takes in a device, unless it is there already. It gets messages from its
// first test on.
func (p *Pusher) Add(ctx context.Context, name string) error {
	if err := access.CheckName(name); err != nil {
		return err
	}
	if p.Address == "" {
		return ErrAway
	}
	err := p.Store.AddDevice(ctx, Device{Name: name, Code: rand.Text(), Key: (rand.Text() + rand.Text())[:keyLength]})
	if errors.Is(err, ErrTaken) {
		return nil
	}
	return err
}

// Setup says how to set up a device that was added.
func (p *Pusher) Setup(ctx context.Context, name string) (Setup, error) {
	d, err := p.device(ctx, name)
	if err != nil {
		return Setup{}, err
	}
	setup := p.Service.Setup(p.Address, d)
	setup.Connected, setup.Tested = d.Address != "", d.Tested
	return setup, nil
}

func (p *Pusher) device(ctx context.Context, name string) (Device, error) {
	devices, err := p.Store.Devices(ctx)
	if err != nil {
		return Device{}, err
	}
	i := slices.IndexFunc(devices, func(d Device) bool { return d.Name == name })
	if i < 0 {
		return Device{}, fmt.Errorf("%w: %s", ErrUnknown, name)
	}
	return devices[i], nil
}

// Remove makes a device get nothing more.
func (p *Pusher) Remove(ctx context.Context, name string) error {
	return p.Store.RemoveDevice(ctx, name)
}

// Knows fails with ErrUnknown when no device has the code.
func (p *Pusher) Knows(ctx context.Context, code string) error {
	devices, err := p.Store.Devices(ctx)
	if err == nil && !slices.ContainsFunc(devices, func(d Device) bool { return d.Code == code }) {
		return ErrUnknown
	}
	return err
}

// Register takes in the address that the app on a device has.
func (p *Pusher) Register(ctx context.Context, code, address string) error {
	return p.Store.Register(ctx, code, address)
}

// Test sends a message to the device with this name, or to every one when it is
// empty, and fails when one does not get it. What waits for the user comes after
// it, even when the device had it before: the user may have had to put the key
// right.
func (p *Pusher) Test(ctx context.Context, name string) error {
	devices, err := p.Store.Devices(ctx)
	if err != nil {
		return err
	}
	if len(devices) == 0 {
		return ErrNone
	}
	if name != "" {
		d, err := p.device(ctx, name)
		if err != nil {
			return err
		}
		devices = []Device{d}
	}
	var failed []error
	for _, d := range devices {
		err := ErrNotYet
		if d.Address != "" {
			err = p.send(ctx, d, Message{ID: "test", Title: "It works", Body: "delta-flume can reach " + d.Name + ". A tap opens your inbox.", URL: p.Inbox.Home(), Loud: true})
		}
		if err == nil {
			p.rest(d.Name, time.Time{})
			err = p.Store.Tested(ctx, d.Name)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", d.Name, err))
		}
	}
	return errors.Join(failed...)
}

// send brings one message to a device, and forgets the address of one that is
// gone, so nothing is sent there again.
func (p *Pusher) send(ctx context.Context, d Device, m Message) error {
	err := p.Service.Send(ctx, d, m)
	if errors.Is(err, ErrGone) {
		return errors.Join(err, p.Store.Gone(ctx, d))
	}
	return err
}

// Keep brings the devices up to date until ctx ends. It compares what each one
// should show with what it got last, so nothing is lost while the server or
// the push service is away, and nothing comes twice.
func (p *Pusher) Keep(ctx context.Context, every time.Duration) {
	works := true
	for {
		err := p.round(ctx)
		if works != (err == nil) && ctx.Err() == nil {
			if works = err == nil; !works {
				p.Log.Warn("cannot look for what the devices should show", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

// pause is how long a device is left alone after something did not get there.
const pause = time.Minute

func (p *Pusher) round(ctx context.Context) error {
	devices, err := p.Store.Devices(ctx)
	if err != nil || len(devices) == 0 {
		return err
	}
	units, err := p.Store.Units(ctx, unit.Unfinished...)
	if err != nil {
		return err
	}
	reports, err := p.Store.UnreadReports(ctx)
	if err != nil {
		return err
	}
	tokens, err := p.Store.Tokens(ctx)
	if err != nil {
		return err
	}
	last, err := p.sent(ctx)
	if err != nil {
		return err
	}
	now := p.news(units, reports, tokens)
	// A device that hangs must not hold up the others.
	var all sync.WaitGroup
	for _, d := range devices {
		if d.Tested && d.Address != "" && !p.isResting(d.Name) {
			all.Go(func() { p.bring(ctx, d, now, last[d.Name]) })
		}
	}
	all.Wait()
	return nil
}

// sent is what every device has got, by its topic.
func (p *Pusher) sent(ctx context.Context) (map[string]map[string]Sent, error) {
	saved, err := p.Store.AllSent(ctx)
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	var still []Sent
	for _, s := range p.unsaved {
		if p.Store.SaveSent(ctx, s) != nil {
			still = append(still, s)
		}
	}
	all := map[string]map[string]Sent{}
	for _, s := range append(saved, p.unsaved...) {
		if all[s.Device] == nil {
			all[s.Device] = map[string]Sent{}
		}
		all[s.Device][s.Topic] = s
	}
	p.unsaved = still
	return all, nil
}

// bring makes one device show what it should.
func (p *Pusher) bring(ctx context.Context, d Device, now []news, last map[string]Sent) {
	waits := map[string]bool{}
	var failed error
	send := func(m Message, s Sent) (goOn bool) {
		s.Device, s.At = d.Name, p.Now()
		if s.Open {
			// First it is noted that nobody knows what the device shows. A message
			// can get there without anyone hearing of it, and then has to be
			// replaced or taken back later.
			before := s
			before.Mark = ""
			if err := p.Store.SaveSent(ctx, before); err != nil {
				failed = errors.Join(failed, err)
				return false
			}
		}
		m.ID = id(d.Key, s.Topic)
		if err := p.send(ctx, d, m); err != nil {
			failed = errors.Join(failed, err)
			return errors.Is(err, ErrRefused)
		}
		// The device has it, even when the server is being stopped.
		if err := p.Store.SaveSent(context.WithoutCancel(ctx), s); err != nil {
			p.Log.Warn("cannot save what was sent", "error", err)
			p.mu.Lock()
			p.unsaved = append(p.unsaved, s)
			p.mu.Unlock()
		}
		return true
	}
	goOn := true
	for _, n := range now {
		waits[n.topic] = n.waits
		if !goOn || !n.waits || knows(last[n.topic].Mark, n.marks) {
			continue
		}
		goOn = send(n.Message, Sent{Topic: n.topic, About: n.about, Mark: strings.Join(n.marks, " "), Open: !n.once})
	}
	for topic, s := range last {
		if !goOn || !s.Open || waits[topic] {
			continue
		}
		if _, known := waits[topic]; !known {
			goOn = send(handled(s.About), Sent{Topic: topic, About: s.About})
		} else if s.Mark != again {
			goOn = send(checking(s.About), Sent{Topic: topic, About: s.About, Mark: again, Open: true})
		}
	}
	if ctx.Err() != nil {
		return
	}
	if failed != nil {
		if p.rest(d.Name, p.Now().Add(pause)) {
			p.Log.Warn("a device does not get every message; they are sent again later", "device", d.Name, "error", failed)
		}
	} else if p.rest(d.Name, time.Time{}) {
		p.Log.Info("a device gets its messages again", "device", d.Name)
	}
}

// id is the same for every message about a topic on one device, so the newest one
// takes the place of the others there. Without the device's key it tells nothing.
func id(key, topic string) string {
	hash := hmac.New(sha256.New, []byte(key))
	hash.Write([]byte(topic))
	return fmt.Sprintf("%x", hash.Sum(nil)[:16])
}

// again is the mark of the message that checking makes.
const again = "again"

// knows reports whether a message with this mark has told all of it.
func knows(mark string, all []string) bool {
	told := strings.Fields(mark)
	return !slices.ContainsFunc(all, func(one string) bool { return !slices.Contains(told, one) })
}

// rest leaves a device alone until a time, or no longer when that is zero. It
// reports whether that is a change.
func (p *Pusher) rest(device string, until time.Time) (changed bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	_, was := p.resting[device]
	if until.IsZero() {
		delete(p.resting, device)
		return was
	}
	if p.resting == nil {
		p.resting = map[string]time.Time{}
	}
	p.resting[device] = until
	return !was
}

func (p *Pusher) isResting(device string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.Now().Before(p.resting[device])
}
