# Target HTTP headers

ZephyrRT's platform-owned requests to a target use a regular desktop-browser header set by
default: a current Chrome User-Agent, `Accept`, `Accept-Language`, the `Sec-Fetch-*` hints and
the matching `sec-ch-ua` client hints. This covers HTTP custom tools, the target health check
and the shared Chromium browser.

Explicit headers configured on an HTTP custom tool always win. The shared browser is launched
with the same User-Agent and `--lang=en-US`, so headless Chromium does not advertise
`HeadlessChrome`.

The previous opt-in per-task `task_user_agents` / `ARTEX-Assessment` label is retired. ZephyrRT
no longer adds an automatic identification User-Agent to target traffic. The request-ID
correlation checker and its example records remain available for engagements that need to
reconcile captured requests with a receiver log.

WebFetch is provided by the Norma client, which sets its own library User-Agent on that one
tool path. The browser, the HTTP custom tool and the health check use the browser set above.
