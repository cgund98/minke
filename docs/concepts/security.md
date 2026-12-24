# Security

What protects the local API, and from whom.

## Who could call it

The API acts for the user. It listens on a loopback port, and "only on this computer" is weaker than it sounds: any web page the user visits can send requests to such a port.

So the API trusts nothing about where a request came from. It must be addressed to this computer, come from Minke's own window, and carry a secret that is new at every start. Each check covers a case the others miss. The exact rules are in [Local API](../reference/local-api.md#who-may-call-it).

## Why it never outlives the window

An API left running after a crash is something the user does not know is there. So the API stops when its connection to the shell closes, whatever the reason.

## What an agent can do

**Agents are not isolated yet.** The only [sandbox](../reference/sandbox.md) runs programs as the user, on the user's computer. An agent can read and change all that the user can, and reach the network.

What stands between an agent and the computer is the CLI's own rules and the user's approval of each call. That protects from mistakes one can see, not from a program that hides what it does. An approval for the session therefore covers only exactly the same call: a pattern that is a little too wide would approve what nobody has read.

**Git hooks run on the computer too.** Minke commits and pushes with the project's hooks, and an agent can change those. That adds nothing now, but it would be a way out of a sandbox that isolates.

The API's token does not reach agents. But they run as the same user, so nothing keeps them from looking for it.

## Rejected alternatives

- **The token in an environment variable or argument.** Other processes can read arguments, and the API's child processes would inherit the environment.
- **A fixed port.** It can be taken, and two copies could not run.
- **Stopping the API with the Tauri shell plugin.** It can only kill, which leaves no time to clean up.
