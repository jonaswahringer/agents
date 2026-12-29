package main

import (
	"context"
	"fmt"
)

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
	fmt.Fprintln(c.stdout, "sent; if a device shows \"Decryption Failed\", give it its key again: in the inbox there, open Notifications")
	return nil
}
