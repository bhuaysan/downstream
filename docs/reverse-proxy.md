# Behind a reverse proxy

Downstream does not terminate TLS. If you put nginx or Caddy in front of it:

- Pass the original `Host` header (`proxy_set_header Host $host;` in nginx; Caddy's `reverse_proxy` does it by default). Downstream blocks writes from other websites. Browsers that send `Sec-Fetch-Site` (current browsers over HTTPS) are checked by that header alone. For browsers that don't send it, Downstream compares `Origin` with `Host`, so with a rewritten `Host` their saves in the UI fail with 403.
- Live updates use server-sent events on `/api/events`. Downstream sends `X-Accel-Buffering: no`, so nginx does not buffer them; with another proxy, make sure it does not buffer that path either.
- Tell Downstream which address the proxy has, so the session cookie gets the `Secure` flag (see below).
- Serve the proxy host over HTTPS only: redirect HTTP to HTTPS and turn on HSTS.

## Secure session cookie

Downstream marks the session cookie `Secure` only when it knows the browser used HTTPS. Behind a proxy it learns that from `X-Forwarded-Proto: https`, and it believes that header only from an address in `trusted_proxies`. Without that setting the cookie is not `Secure`, and a browser would also send it over plain HTTP.

1. Set `trusted_proxies` to the proxy's address as Downstream sees it: the TCP peer of the connection, not the public address of your server. Trust only the proxy. Don't use a wide range like `172.16.0.0/12`: connections to a published port arrive from the Docker bridge's gateway address, so that range would trust every client in your LAN too.

   With Compose, add both to your file and put the proxy and Downstream on a network with a fixed subnet and give the proxy a fixed address:

   ```yaml
   services:
     proxy:
       networks:
         web:
           ipv4_address: 172.30.0.10
     downstream:
       environment:
         DOWNSTREAM_TRUSTED_PROXIES: "172.30.0.10"
       networks: [web]
   networks:
     web:
       ipam:
         config:
           - subnet: 172.30.0.0/24
   ```

   `DOWNSTREAM_TRUSTED_PROXIES` takes a comma-separated list and replaces `trusted_proxies` from `config.yaml`. Trusting the whole subnet (`172.30.0.0/24`) is fine only if Downstream's port is not published, since the subnet also contains its gateway.

2. Have the proxy send `X-Forwarded-Proto: https`. Caddy's `reverse_proxy` does this by default. In nginx:

   ```nginx
   location / {
       proxy_pass http://downstream:8080;
       proxy_set_header Host $host;
       proxy_set_header X-Forwarded-Proto $scheme;
   }
   ```

Downstream reads no other forwarded header. `X-Forwarded-For`, `Forwarded` and `X-Real-IP` are ignored, so the client address, the check against writes from other websites and the limit on login attempts all use the address of the TCP connection, which behind a proxy is the proxy itself. A request from an address outside `trusted_proxies` never gets a `Secure` cookie from the header, whatever it sends. The exact rule is in [api.md](api.md), "Session".

## Open tabs and the event stream

Each open Downstream tab holds one connection for live updates (`/api/events`). Browsers allow six connections to one host over plain HTTP/1.1. With six or more visible tabs or windows, requests wait until a connection closes. A hidden tab closes its connection and opens it again when you show the tab.

Over HTTPS, a reverse proxy can serve the browser over HTTP/2, which does not have that limit. Downstream does not terminate TLS, so the proxy has to provide HTTP/2.

## Limits

A path prefix such as `/downstream/` is not supported: assets, `/api` and the cookie path are absolute. Serve Downstream on its own host name.
