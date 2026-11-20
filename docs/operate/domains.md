# Domains and HTTPS

Factory serves HTTPS itself. It gets its certificates from Let's Encrypt, renews them in time, and shows how that goes. No proxy such as Caddy is needed in front. Everything is set in **Settings → Domains and HTTPS**; nothing goes in files.

## What the domains are for

| Domain | For | Certificate | You set up |
|---|---|---|---|
| Interface, e.g. `factory.example.com` | The web interface and the documentation under `/docs` | One name, proven over HTTP on this server | An A record (and AAAA if the server has IPv6) pointing at the server |
| Previews, e.g. `preview.example.net` | Every published port at `<port>-<key>.preview.example.net` | A wildcard `*.preview.example.net`, proven with a DNS TXT record | A wildcard record pointing at the server, and an API token of the DNS provider |
| Join address, e.g. `factory.example.com:7443` | Where hosts connect | Factory's own certificate authority; no public certificate | Nothing more, once the interface's domain points at the server |

Why a wildcard for previews: a certificate per preview would put every run's preview address, and with it the run's key, into the public certificate transparency logs. A wildcard certificate names only the domain.

Why the previews need a domain of their own: pages in a preview are arbitrary code. If the preview domain and the interface's domain shared a registrable domain (as `preview.example.com` and `factory.example.com` do), a preview could set cookies the interface receives. The page warns about that.

::: warning Sign-in comes next
Until Factory has sign-in, the interface's domain serves only the documentation and a page that says to use an SSH tunnel. The API answers 403 there. The interface itself stays on `127.0.0.1:8080`.
:::

## Setting it up

1. Point DNS at the server: an A record for the interface's domain, and a wildcard A record for the preview domain. The page shows the server's public addresses.
2. Make sure ports **443** and **80** are reachable from the internet, also through a cloud firewall if there is one. Port 80 answers the certificate checks and sends visitors on to HTTPS.
3. In Settings → Domains and HTTPS, turn on **HTTPS from Factory**, enter the domains, choose the DNS provider and paste its token.
4. Leave **Test certificates** on for the first try. They come from Let's Encrypt's staging service, which browsers do not trust but which allows many attempts. Once both certificates show *valid*, turn it off and save; real certificates follow within a minute.
5. Use **Check DNS** to see what public DNS answers for each name and whether the DNS token is accepted.

When the preview certificate is valid, new preview addresses start with `https://`, and plain HTTP addresses of previews redirect to HTTPS. Until then previews stay on plain HTTP.

The page offers to switch the join address to the interface's domain, so join commands keep working when the server's IP address changes.

## DNS providers

The token stays on the server, encrypted like the other credentials, and is used only to add and remove the `_acme-challenge` TXT record. Agents never get it, and it does not appear under Credentials.

| Provider | Token |
|---|---|
| Hetzner | In the Hetzner Console, open the project that holds the zone, then Security → API tokens, and create a token with read and write access. Tokens from the old DNS Console stopped working when Hetzner shut that API down in May 2026. |
| Cloudflare | My Profile → API Tokens → Create Token, template "Edit zone DNS", limited to the zone. |

A new token is tried before it is stored: Factory asks the provider for the zone of the preview domain, and a wrong or too weak token is refused at once.

## Certificates

Each certificate shows its state (*waiting*, *getting it*, *valid*, *failed*), its issuer, until when it is valid and when renewal starts: a third of its lifetime before the end. A failed attempt keeps its error next to the certificate, and Factory tries again by itself with growing pauses. The certificates and the Let's Encrypt account key are in `central/certs` in the data directory.

The most common failures:

| Error mentions | Cause |
|---|---|
| `connection refused`, `timeout` during the HTTP check | Port 80 or 443 is not reachable from the internet. |
| `NXDOMAIN`, `no valid A records` | The record is missing or still on its way; see Check DNS. |
| `rateLimited` | Too many attempts with real certificates; use test certificates until it works. |
| `did not accept the token` | Wrong token, or one without write access to the zone. |
| a timeout waiting for the TXT record | The zone is not served by the chosen provider, or its name servers are slow. |

## Without HTTPS from Factory

With HTTPS off, previews are served over plain HTTP on the address given by `--preview-addr`, under the preview domain. Without a preview domain of your own, Factory uses `<public IPv4>.sslip.io`, which resolves to the server without any DNS setup. If you run a TLS proxy of your own in front, set the previews' scheme to `https` on the same page.
