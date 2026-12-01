# Backup servers and block accounts

Servers are tried by priority, lowest number first. If an article is missing on one server (NNTP 430), Downstream asks the next one. A segment counts as failed only after every server has missed it. Give a backup server a higher priority number than your main server.

## Block accounts

A block account is a prepaid amount of download volume at a news provider, for example 500 GB. Use it as a backup: Downstream asks it only for articles that the main server does not have.

Set two numbers in **Settings → Servers**:

- **Block size.** The size of the block as the provider sells it, for example `500 GB`. Downstream uses decimal sizes, as providers do: 1 GB is 10⁹ bytes.
- **Used amount.** How much of the block is already used, from the provider's account page. Downstream adds what it downloads from this server after that.

Leave the block size at 0 for a normal server.

Downstream's count runs a little below the provider's. It leaves out replies such as "article not found" and the last seconds before a crash. If the provider shows more used, enter the provider's number.

When a block runs low or out:

- **Less than 10 % left.** The run bar shows a `server-quota-low` warning with what is left. Downloads go on as usual.
- **None left.** Downstream stops this server, and the run bar shows `server-quota-used-up`. Jobs go on with your other servers. An article that only the block account had is marked missing.

To top up, buy more volume at the provider. Then raise the block size in Settings, or lower the used amount to the provider's number. The server starts again once something is left. A connection test alone does not restart it.

If the provider rejects the login of a server with a block, the message also says to check whether the block is used up.

For developers: [block-accounts.md](block-accounts.md) describes how this is built.
