package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jonaswahringer/delta-flume/src/internal/bark"
)

const pushAddUsage = `delta-flume push add lets a phone or computer of yours get a message when
something waits for you.

  --name  the device, such as iphone

It asks for the device's address in the Bark app, https://<server>/<device key>.
Leave out what the app's examples have after the key. The address is a secret,
so it is not a flag. If the server wants a login, put it in front:
https://<user>:<password>@<server>/<device key>
`

func pushAdd(ctx context.Context, c call) error {
	flags := c.flags(pushAddUsage)
	name := flags.String("name", "", "")
	if done, err := c.parse(flags, "name"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	fmt.Fprint(c.stderr, "Address in Bark: ")
	line, err := readLine(ctx, c.stdin)
	if err != nil {
		return err
	}
	address := strings.TrimSpace(line)
	if address == "" {
		return errors.New("no address was given")
	}
	key, err := server.AddPushDevice(ctx, *name, address)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, `added %s

Its messages are encrypted. Open Push Encryption in the Bark app there, and set:
  %s
  key %s
It gets its first message with: delta-flume push test --name %s
`, *name, bark.Settings, key, *name)
	return nil
}

func pushList(ctx context.Context, c call) error {
	if done, err := c.parse(c.flags("delta-flume push list shows the devices that get messages.\n")); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	names, err := server.PushDevices(ctx)
	for _, name := range names {
		fmt.Fprintln(c.stdout, name)
	}
	return err
}

const pushRemoveUsage = `delta-flume push remove makes a device get no more messages.

  --name  the device, as delta-flume push list shows it
`

func pushRemove(ctx context.Context, c call) error {
	flags := c.flags(pushRemoveUsage)
	name := flags.String("name", "", "")
	if done, err := c.parse(flags, "name"); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	if err := server.RemovePushDevice(ctx, *name); err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "removed %s\n", *name)
	return nil
}

const pushTestUsage = `delta-flume push test sends a message to your devices, and then again all that
waits for you.

  --name  only to this device
`

func pushTest(ctx context.Context, c call) error {
	flags := c.flags(pushTestUsage)
	name := flags.String("name", "", "")
	if done, err := c.parse(flags); done {
		return err
	}
	server, err := dial()
	if err != nil {
		return err
	}
	if err := server.TestPush(ctx, *name); err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "sent; if a device shows \"Decryption Failed\", set its key and test again")
	return nil
}
