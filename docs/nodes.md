# Supported nodes

Node Manager supports Bitcoin Core, Monero, Tari, Litecoin, Dogecoin,
Bitcoin Cash Node, and Zcash through Zakura. Select any non-empty combination in
setup. Each selected chain gets a separate data directory and resource profile.
RPC credentials are separate for each authenticated endpoint; the dashboard has
its own password.

Upgrades from `bitcoin-starter-stack` move the managed directories to the
`node-manager` paths and leave compatibility symlinks behind; chain data is
never copied or relocated across filesystems.

## Storage and resource planning

Pruning limits retained history, but every node still downloads and validates
its chain. A block-retention setting does not include chainstate, indexes, logs,
temporary compaction space, or future growth.

| Node | Default retained history | Disk planning allowance | Sync budget | Post-sync compact budget | Qualification |
|---|---:|---:|---:|---:|---|
| Bitcoin Core | 10,000 MiB of block files | 28–56 GiB total | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 2 GiB | Short capped trial passed; 24-hour qualification pending |
| Monero | Native pruned mode | 120–150 GiB; upstream reported about 105 GiB pruned on October 5, 2026 | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 2 GiB, plus its wallet service | Not yet qualified |
| Tari | 10,000-block pruning horizon | No current measured total; use an expandable volume and measure after first sync | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 4 GiB for the node, plus a 0.5 CPU / 512 MiB view-only wallet sidecar | Node startup and native wallet lifecycle/authentication proven; funded pruned full-sync balance and sustained caps not qualified |
| Litecoin | 10,000 MiB of block files | Provisional 28–56 GiB; current full-sync total is not measured | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 2 GiB | Binary and runtime startup proven; full sync not qualified |
| Dogecoin | 10,000 MiB of block files | Provisional 28–56 GiB; current full-sync total is not measured | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 2 GiB | Binary and runtime startup proven; full sync not qualified |
| Bitcoin Cash Node | 10,000 MiB of block files (pruned); the balance index works on a pruned node | Archival: 231 GiB of block files reported by a public Bitcoin Cash Node on 2026-11-16 ([bch.chaingraph.cash](https://bch.chaingraph.cash/node-status)), plus chainstate and the index, not measured here. Pruned: provisional 28–56 GiB | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 2 GiB | Signed upstream binary and runtime startup proven; full sync not qualified |
| Zcash / Zakura | Pruned state with 10,000 retained blocks | Upstream's published snapshot was roughly 10 GiB when checked; plan 28–56 GiB on an expandable volume until a full sync is measured | Uncapped; plan around 2 CPU / 4 GiB RAM | 1 CPU / 4 GiB | Pruning, Tor bootstrap, and RPC proven; full sync not qualified |

All six non-Bitcoin adapters have passed native-daemon startup and dashboard
checks on an Apple Silicon Mac using Docker Desktop. These checks cover Tor
routing and published endpoint access; they do not establish full-sync disk
usage or sustained operation within the compact budgets. Linux runs the same
checks separately for every chain in CI.

The Litecoin, Dogecoin, Bitcoin Cash, and Zcash figures are planning allowances,
not measured usage. Tari has no defensible total-size estimate yet, so do not put
it on a fixed small volume. The dashboard shows live chain and free-disk values;
record the final size after the first complete sync and leave growth headroom.
The combined planning range for the six chains with byte estimates is roughly
260–430 GiB before growth, temporary compaction space, Docker images, and host
headroom. Tari is additional and unknown; a pruning horizon is a block count,
not a disk-size estimate.

Monero's base figure comes from its
[official remote-node guide](https://docs.getmonero.org/interacting/remote-nodes/).
Tari pruning follows its
[syncing and seeding specification](https://rfc.tari.com/RFC-0140_Syncing_and_seeding).
Bitcoin-family pruning retains a configured amount of recent block files while
keeping the live chainstate.

Budgets apply **per node**. Bitcoin plus Monero in compact mode therefore needs
up to 4 GiB for the daemons. Litecoin, Dogecoin and Bitcoin Cash need up to 2 GiB each, and Tari and Zcash up to 4 GiB each. Add
memory and CPU for Tor, the Go dashboard, Docker, filesystem cache, the operating
system, and wallet sidecars. Tari's sidecar has its own 0.5 CPU / 512 MiB ceiling;
it is not included in the Tari base node's 1 CPU / 4 GiB budget and is not yet
qualified under sustained load. Sync one chain at a time on a small
host. A container cap on a larger test machine does not qualify a real VPS with
the same total RAM.

Selecting all seven nodes sets base-node ceilings totaling 7 CPUs and 18 GiB.
The Monero wallet sidecar adds 0.5 CPU and 1 GiB and the Tari one 0.5 CPU and
512 MiB, making 8 CPUs and 19.5 GiB of container ceilings before Tor,
dashboard, Docker, filesystem cache, and the host. This is cap arithmetic, not measured simultaneous use or a
qualified minimum machine.

Tari's native wallet database is owner-only but not encrypted by its wallet
password: Tari v6.1 stores the private view key in plaintext SQLite data. Use an
encrypted host disk or encrypted volume backing store when encryption at rest is
required. The key cannot spend, but it reveals wallet funds and history.

## Dashboard data

Panels share sync progress, block height, peers, disk space,
endpoint status, and price fields. A value the native daemon cannot supply is
shown as unavailable rather than estimated or copied from another chain. Tari
does not report an uptime or fee estimate through its status API. Every panel
shows the same badge, "Pruned" or "Full", for the mode the node runs in. Monero,
Tari and Zcash always run pruned, so they always read "Pruned"; Bitcoin,
Litecoin, Dogecoin and Bitcoin Cash show what the daemon reports.

Fee estimates retain their native units: Litecoin uses litoshi/vB, Dogecoin uses
DOGE/kB, and Bitcoin Cash uses sat/B. Bitcoin Cash reports one general estimate;
Litecoin and Dogecoin report 1-, 3-, and 6-block targets when enough observations
are available. An insufficient-history response is shown as unavailable.
Zcash displays its standard ZIP-317 fee separately from an estimate.

Wallet capabilities differ by chain:

| Node | Dashboard wallet view |
|---|---|
| Bitcoin | Public addresses, descriptors, and extended public keys; confirmed UTXOs come from the local node. |
| Monero | Primary address plus private view key, with optional signed key images. Without complete key images, the amount is received-only rather than a verified current balance. |
| Litecoin | Address-only confirmed UTXO snapshots from the local node. |
| Bitcoin Cash | Address-only confirmed UTXO snapshots from the local node. |
| Dogecoin | Address-only confirmed UTXO snapshots from the local node with `dogecoin.utxo_index`, pruned or archival, which Dogecoin installs from the dashboard turn on; the index seeds from a copy of the node's chainstate. Without it, the watch card gives a reason instead of a balance: the pruned daemon cannot discover an arbitrary address balance. With the opt-in `dogecoin.watch_wallet` (archival node, fresh unpruned sync, hours-long rescans, disk not yet measured here), public addresses are read from the local node's watch-only wallet and the Dogecoin Foundation address is shown as an example. |
| Zcash / Zakura | **Wallet balance** needs `zcash.address_index`, which new Zcash installs from the dashboard turn on (slower and less secure upstream than checkpoint sync, disk not yet measured). Existing installs keep their setting, and enabling it later needs a fresh data directory and resync. With it, transparent `t1`/`t3` addresses are read from the local node and the Zcash Community Grants address is shown as an example. |
| Tari | One native view-only wallet using a public spend key, private view key, and optional `YYYY-MM-DD` birthday. Blank birthday scans from genesis. No seed or private spend key is accepted. |

On fresh dashboard state, Monero includes the sourced Monero General Fund as a
received-only example, Litecoin includes Linux Mint, and Bitcoin Cash includes
Bitcoin Cash Node. Source installs may also seed a public Binance Bitcoin
address; pruned APT and Homebrew installs default to no Bitcoin example. Public
examples are excluded from personal totals. Tari has no example, because no organisation publishes a Tari view key, and accepts one
imported view-only wallet. Zcash adds the Zcash Community Grants example only with
`zcash.address_index`. Dogecoin adds the Dogecoin Foundation example with
`dogecoin.utxo_index` or `dogecoin.watch_wallet`. The balance index serves it; with
only `dogecoin.watch_wallet` it is never imported or scanned and shows as unscanned.

Litecoin and Bitcoin Cash use their native `scantxoutset` RPC after sync. The
dashboard caches the confirmed result for an hour (Zcash refreshes on each new
block) and records balance snapshots;
it does not reconstruct transaction history, spent outputs, or mempool activity.
New entries stay **Pending** until a scan completes. A failed refresh keeps the
last confirmed result and marks it **Stale** or **Error** rather than replacing it
with zero. Litecoin and Bitcoin Cash public examples are excluded from personal totals. No chain falls
back to an external block explorer.

## Default setup and adding nodes

Package installation does not start services or prompt. Run
`sudo node-manager init` for APT, `node-manager init` for Homebrew, or
`./stack init` for source. A fresh setup starts Bitcoin only, downloads missing
images, uses default data directories, and leaves node LAN interfaces closed.
The dashboard gets one generated 32-character password on a new install,
chooses a private LAN address automatically, and prints its URL and where the
password is saved, never the password itself.
Use it on a trusted LAN. Configuration rejects missing or empty dashboard
passwords before applying changes.

Use **Settings → Node set → Install** to add a chain later. A confirmation dialog
shows the node's estimated post-sync disk use and fills in its default absolute
host data folder. It also lists the interfaces that node can expose—RPC, ZMQ, or
gRPC as applicable—with their default ports. Every interface starts closed;
opening one is an explicit choice in this dialog. The dialog's **Install on Save**
(or **Move on Save**) only checks the values and marks the row; Settings →
**Save** sends it, and clicking the marked row undoes it.
The host runs one change at a time. While it runs, the node's row reads
"Installing…" (or "Moving data…" for a data move), and the other Node set
controls stay disabled until it finishes or fails. This holds across page
reloads.

Choose a new or empty data folder. The host rejects symlinked folders and
locations that overlap application settings or other sensitive application paths;
it never changes ownership recursively on existing files. To reuse an existing
chain database, set its path in `config.json` and apply that configuration.

APT management helpers can write only inside the package’s managed directories.
Use the default `/var/lib/node-manager/data/<node>` path, or mount
another disk at that path. An arbitrary external path such as `/mnt/...` or
`/home/nodes/...` needs an administrator to grant that exact directory to the
node-control and port-control systemd services first. Homebrew uses the current
user’s filesystem permissions.

After confirmation, the host validates the folder and checks each enabled port
for conflicts before it stops or recreates anything. A rejected request leaves
the current stack running and reports the folder or port problem in Settings.
An accepted installation uses versioned project images and the normal host
Docker connection; it does not route the image download through a node
container. It retains existing nodes and data. The node appears in the overview
once the host confirms installation, and progress or errors remain visible in
Settings.

For another combination or storage location on first start, create
`config.json` before `init`; see [first-start customization](getting-started.md#customize-before-first-start).
Package data defaults to `/var/lib/node-manager/data/<node>`; Homebrew
uses user-owned Application Support/XDG data, and source uses `./data/<node>`.

Fresh managed installs use the `compact` resource profile: sync is uncapped,
then repeated healthy, current sync checks activate the table's per-node
ceiling with no extra swap. Source first-start selections and existing profiles
remain off unless configured; nodes installed later from the dashboard select
`compact`. These are editable budgets, not claims that every chain has passed
sustained operation within them.

View-only wallets are optional steps in their dashboard cards. Keep endpoint
credentials separate from personal view-only material; never enter a seed
phrase or private spend key. **Node controls**, after wallets, contains separate
**Alerts** and **LAN access** sections followed by deactivation. Credential reveal
and reset require a dashboard sign-in from the last 15 minutes.
Monero ZMQ and Tari gRPC have no password controls.

Global Settings also contains launch at boot/login, Thermal throttle,
Appearance, Telegram, and Healthchecks. The Dashboard password is in the User
dialog (person icon), and the three-line Events button lists the
[event log](operations.md#event-log). Launch at boot/login is managed by APT
and Homebrew installations; source installs show it as unavailable. Turning it
off does not stop running nodes; it controls future starts. The read-only
**Config** section immediately below Healthchecks shows the exact host
`config.json` path reported by the installed helper.

## Peer connections

Every node container sits on an internal Docker network with loopback-only DNS
and no route out; only the Tor container can reach the internet. By default
(`network.clearnet_over_tor`) nodes reach clearnet peers through Tor exit
relays as well as onion peers, and Bitcoin, Litecoin and Bitcoin Cash accept
incoming connections through an onion service (`network.inbound_connections`).
See [Tor networking](configuration.md#tor-networking).

| Node | Outbound peers | Incoming | Off switch |
|---|---|---|---|
| Bitcoin | Onion and clearnet through the Tor SOCKS proxy; DNS seeds resolved by Tor | Onion service published by the Tor container to bitcoind's internal address | `-onlynet=onion` / outbound-only |
| Litecoin, Bitcoin Cash | Same, with `dnsseed=1` through the proxy | Same; the plain P2P listener binds loopback only | `onlynet=onion`, `dnsseed=0` / outbound-only |
| Dogecoin | Onion and clearnet through the Tor SOCKS proxy, with `dnsseed=0` and up to 8 current seed peers as `addnode` (below) | None: Dogecoin 1.14 cannot advertise current (v3) onion addresses | `onlynet=onion`, no seed lookup |
| Tari | `tcp_tor` transport: onion and clearnet peers, proxy bypass off | None: its onion is created by Tari's built-in Tor, which has no route out, so it is never published | `tor` transport (onion only) |
| Monero | Clearnet peers through `proxy=socks5://`; transactions relay over Tor (`tx-proxy`) | None (`in-peers=0`) | None: Monero syncs blocks only from clearnet peers |
| Zcash (Zakura) | Four bootstrap seeds, each through a Tor SOCKS4A bridge in the Tor container; peers it discovers are unreachable | None | None: Zakura has no SOCKS proxy support |

Dogecoin's two DNS seeds (`seed.multidoge.org`, `seed2.multidoge.org`) cannot be
resolved by Tor exit relays, and most of the seed addresses built into Dogecoin
1.14.9 (from February 2024) no longer answer. A fresh node relying on them took
30 to 75 minutes to reach a few peers in testing. So the Dogecoin container looks
the two seed names up through Tor with DNS-over-HTTPS (Cloudflare's resolver,
reached through a Tor exit) and adds up to 8 of the returned IPv4 addresses as
`addnode`. It drops private, loopback, link-local, shared, documentation,
benchmarking, multicast and reserved addresses, and turns off Dogecoin's own DNS
seeding, which only fails through Tor. In testing, fresh nodes had 6 and 7 peers
within 2 minutes this way. The list is current because it comes from the
seeders' live answers. After one lookup succeeds, later starts use the node's
saved peer list and make no lookup. A start whose data directory has no saved
peer list (`peers.dat` missing or empty), for example after a restore or a copy
that leaves peer files out, looks up again. If a lookup fails three times, for example
while Tor is still starting, the node starts from its built-in seeds and tries
the lookup again on its next start. Onion-only mode
(`network.clearnet_over_tor: false`) makes no lookup.

The Tor container publishes the incoming onion services itself, from a static
directory per node, and has no control port. The nodes get only their public
onion hostname through a read-only volume, so a compromised node cannot read
Tor's keys or reconfigure Tor for the other nodes.

## Private-LAN endpoints

All node endpoints are off by default and accept only an IPv4 address assigned
to the host's private LAN. The host helper rejects public, wildcard, loopback,
malformed, conflicting, and already-used bindings before applying a change.

| Node | Default host port | Authentication and intended use |
|---|---:|---|
| Bitcoin Core | 8332 | Generated Bitcoin RPC login; trusted wallet apps |
| Monero restricted RPC | 18081 | Generated Digest-auth login; wallets and mining software such as P2Pool |
| Monero ZMQ | 18083 | No application authentication; trusted P2Pool host only |
| Tari gRPC | 18142 | No application authentication; a remote mining client on a trusted LAN or WireGuard link |
| Litecoin | 9332 | Generated Litecoin RPC login |
| Dogecoin | 22555 | Generated Dogecoin RPC login |
| Bitcoin Cash Node | 8332 | Generated Bitcoin Cash RPC login |
| Zcash | 8232 | Generated login to the dashboard's authenticated read-only proxy; native Zakura RPC is never published |

The public P2P runtime stays behind Tor whether or not a LAN endpoint is
enabled. These LAN services are plaintext inside the trusted network. Never
forward them to the public internet.

The dashboard shows credentials only for the authenticated endpoints in this
table. Monero ZMQ and Tari gRPC are intentionally unauthenticated and never show
a username or password.

## Remote mining

For Monero, enable restricted RPC and, when P2Pool needs it, ZMQ. Enter the
server's private address, the configured ports, and the **Monero RPC** login in
the mining software. The dashboard login is unrelated. ZMQ has no password.

For Tari, enable gRPC on port 18142 and point the mining client at this host
and the gRPC port. The endpoint is plaintext unauthenticated gRPC, so use only a
trusted LAN or WireGuard link.
The allowlist supports node status, mining-template creation, and block
submission. The stack runs no miner or payout key. Its separate internal
view-only wallet service has no published port and is not part of the mining
endpoint.

## Deactivation

An authenticated dashboard user can deactivate one configured node. The host
helper gracefully stops only that daemon and its dependent wallet service,
keeps its data and configuration, and leaves its tower visible but inactive.
Activating it starts the same configured service again. An upgrade also
refreshes the image of every node already on the machine, running or not. If a
node's image is still missing, activating it first downloads the image. That
needs internet access and can take a few minutes; if it fails, the panel keeps
the reason on screen. At least
one node must remain configured; deactivation keeps the chain and its data, and
[deleting a node](#deleting-a-node) is a separate, destructive step.
Reactivate the node before attempting an RPC credential reset.

If an active node's container stops for any other reason (`node-manager stop`,
`docker stop`, a crash after its restarts ran out), the host helper reports it
within about a minute. The tower turns grey, the panel shows Stopped, and
**Start node** brings its services back without changing its configuration.
Without a fresh host report the dashboard assumes the node is running; alerts
still treat a stopped node as offline. The report comes from the resource-profile
host helper, which runs on Homebrew and on APT whenever a node uses the
`compact` resource profile (the default for setup selections and dashboard
installs).

While a settings change restarts a node, its tower turns grey and the panel
shows a **Restarting** badge with "Restarting after a settings change…". This
covers applying the pending configuration, the clearnet-over-Tor and incoming
connection switches, installing or moving a node, activating a node, and
resetting its RPC password. The node counts as restarting from the request until
its RPC answers again, for at most 10 minutes, and node-down alerts wait for it.
After an apply, only the nodes whose containers were recreated stay marked; the
dashboard keeps probing them so the mark clears as soon as they answer.
LAN port changes restart only Tor and the dashboard, so nodes keep their normal
display. A node that failed to start shows Stopped with the reason instead.

A node that fails to start is stopped instead of retried forever. With launch
at boot on, Docker restarts a crashing container indefinitely. When a node's
container keeps exiting with an error within a minute of each start for 10
minutes, with at least 5 restarts since the host helper first saw it failing,
the helper stops it. With launch at boot off, Docker gives up by itself after 5
restarts. Either way the helper logs one Host event, "<Node> is not coming up
… Last error: <reason>", which Telegram receives when it is set up, and the
panel shows Stopped with the same reason: the container's last log line before
it exited, or "It ran out of memory while starting." **Start node** tries
again. A run of a minute or longer clears the
record, so a node that crashes after running a while keeps Docker's normal
restarts, and a boot-time problem that clears within 10 minutes is retried as
before.

When installing a node from Settings fails after its configuration was written
(an image that cannot be pulled, a configuration that does not apply), the prior
configuration is restored, Settings shows the last error line from the failing
step, and a Host event "<Node> install failed: <error>" is logged and sent to
Telegram.

Error lines shown or sent this way never carry credentials: a line that
mentions a password, secret, token, login, auth, cookie, key, seed or onion
address, or that holds any 40-character run of letters and digits, is replaced
by a generic message ("It exited with an error." for a node that fails to
start; no detail for an install). An alert that cannot be written because the
dashboard is down is retried each minute until it is.

Zcash's Zakura images for x86-64 need a processor with the BMI2 and ADX
instructions (Intel Core 5th generation or newer, or AMD Ryzen); without them
`zakurad` exits at startup. On such a host Settings disables Zcash's Install
button with that reason, and the host helper rejects the install. ARM hosts are
not affected.

## Deleting a node

**Settings → Node set → Delete…**, next to **Move data…**, removes a node so it
can be installed again from scratch. The button is enabled only for an installed
node that is already deactivated and is not the last installed node; otherwise
the reason shows under the row. The confirmation dialog warns that the step
cannot be undone and lists exactly what goes: the node's data folder shown in
Settings, its balance-index or wallet Docker volumes (Bitcoin `utxo_index`,
Litecoin `utxo_index_litecoin`, Bitcoin Cash `utxo_index_bitcoincash`, Dogecoin
`utxo_index_dogecoin`, Monero
`monero_wallets`, Tari `tari_wallet` and `tari_wallet_data`), its `config.json` section with the credentials in it, and
the watch-only wallets you added for that coin with their saved balances and
history. Delete stays disabled until you type the node's name (`zcash`,
`bitcoincash`, and so on). Like Install and Move data, **Delete on Save** only
marks the row; Settings → **Save** sends it, and clicking the marked row undoes
it. Other nodes, their data and their wallets are never touched.

The host re-checks everything under its configuration lock and refuses an active
or uninstalled node, the last installed node, a request without the typed name,
and any data folder that is a symbolic link, resolves outside its own path, is
`/`, your home folder, an ancestor of or equal to the app, state, config or
Docker directories, overlaps another node's folder, or is not writable by the
host helper (on APT, a folder outside the managed directories needs the same
administrator grant as install and move). It then removes the
node's section (Bitcoin is written as `{"enabled": false}` and its configured
wallets are dropped) and applies the new configuration first. If that apply
fails, the previous configuration is restored and nothing is deleted. Only after
a successful apply does it remove the node's containers, volumes and data folder
contents, clear its resource-profile and seed state, and log a `Host: <Node>
deleted` event. The dashboard then removes that coin's watch-only wallets,
balance history and scan caches; it keeps retrying until they are gone, so a
dashboard restart in between loses nothing. The host helper hands the wallet
removal to the dashboard before it removes any data and keeps a pending marker
until that handoff succeeds, so a failed handoff is retried on the helper's next
run rather than leaving the wallets behind. If some data cannot be removed
(for example a volume still in use), the status reads "Node deleted, but some of
its data could not be removed" and the leftovers must be cleaned by hand before
reinstalling, because the install dialog only accepts an empty data folder.
