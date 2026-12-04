package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/i9wa4/tmux-a2a-postman/internal/config"
)

// RunWorkspaceGetInstructions shows only the native caller's configured role.
// It neither opens a mailbox nor creates an operating session.
func RunWorkspaceGetInstructions(args []string) error {
	flags := newWorkspaceFlags("get-instructions")
	source, err := flags.source(args)
	if err != nil {
		return err
	}
	if flags.fs.NArg() != 0 {
		return fmt.Errorf("get-instructions accepts no positional arguments")
	}
	ctx := context.Background()
	c, err := openWorkspaceCommand(ctx, source)
	if err != nil {
		return err
	}
	caller, err := c.namedCaller(ctx)
	if err != nil {
		return err
	}
	policy, err := c.topology.RecipientPolicy(ctx, c.topologyPath)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(os.Stdout, renderOwnInstructions(policy, c.topology, source, caller.Name(), c.caller.Caller.Role))
	return err
}

func renderOwnInstructions(policy config.RecipientPolicy, topology config.WorkspaceTopology, source config.Source, session, node string) string {
	var text strings.Builder
	text.WriteString("# Postman instructions for `" + node + "`\n\n")
	if source.Builtin {
		text.WriteString("Configuration: builtin default `postman.md`\n")
	} else {
		text.WriteString("Configuration: `" + source.Path + "`\n")
	}
	text.WriteString("Session: `" + session + "`\nRole: `" + node + "`\n")
	if identity := topology.PolicyIdentity(); identity != "" {
		text.WriteString("Configuration policy: `" + identity + "`\n")
	}
	text.WriteString("\n## Operating instructions\n")
	renderRecipientPolicySections(&text, policy, node)
	contacts := recipientContactsForAddresses(policy, recipientAddresses(topology, node), nil)
	text.WriteString("\n## Configured contacts\n\n" + contacts + "\n\nThese are configured routes, not verified live peers. A send still verifies the native recipient. This role view creates no task, mail, reply obligation, approval, or new authority.\n")
	return text.String()
}
