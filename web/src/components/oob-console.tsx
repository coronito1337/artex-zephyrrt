"use client";

import * as React from "react";

import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

type ControlFrame = { type?: string; state?: string };

// ConsoleOverlay is the guarded xterm-style viewer/typing surface for a live OOB
// shell session. It only renders the WebSocket stream; the attach ticket and all
// scope/RoE/window checks happen server-side before the ws_url is issued.
export function OOBConsoleOverlay({
  wsUrl,
  title,
  onClose,
}: {
  wsUrl: string;
  title: string;
  onClose: () => void;
}) {
  const [out, setOut] = React.useState("");
  const [status, setStatus] = React.useState("connecting");
  const [line, setLine] = React.useState("");
  const wsRef = React.useRef<WebSocket | null>(null);
  const bottomRef = React.useRef<HTMLDivElement | null>(null);

  const append = React.useCallback((s: string) => {
    setOut((prev) => {
      const next = prev + s;
      return next.length > 300000 ? next.slice(next.length - 300000) : next;
    });
  }, []);

  React.useEffect(() => {
    const proto = window.location.protocol === "https:" ? "wss:" : "ws:";
    const ws = new WebSocket(`${proto}//${window.location.host}${wsUrl}`);
    ws.binaryType = "arraybuffer";
    wsRef.current = ws;
    const decoder = new TextDecoder();
    ws.onopen = () => setStatus("connected");
    ws.onclose = () => setStatus((s) => (s === "closed" ? s : "disconnected"));
    ws.onerror = () => setStatus("error");
    ws.onmessage = (ev) => {
      if (typeof ev.data === "string") {
        if (ev.data.startsWith("{")) {
          try {
            const m = JSON.parse(ev.data) as ControlFrame;
            if (m && typeof m.type === "string") {
              if (m.type === "meta") {
                setStatus("attached");
                return;
              }
              if (m.type === "closed") {
                append(`\n[session closed: ${String(m.state ?? "")}]\n`);
                setStatus("closed");
                return;
              }
              if (m.type === "pong") return;
            }
          } catch {
            /* not a control frame */
          }
        }
        append(ev.data);
      } else if (ev.data instanceof ArrayBuffer) {
        append(decoder.decode(new Uint8Array(ev.data), { stream: true }));
      }
    };
    return () => {
      try {
        ws.close();
      } catch {
        /* ignore */
      }
      wsRef.current = null;
    };
  }, [wsUrl, append]);

  React.useEffect(() => {
    bottomRef.current?.scrollIntoView({ block: "end" });
  }, [out]);

  function sendRaw(bytes: Uint8Array) {
    const ws = wsRef.current;
    if (!ws || ws.readyState !== WebSocket.OPEN) {
      toast.error("console is not connected");
      return;
    }
    ws.send(bytes);
  }

  function sendLine() {
    sendRaw(new TextEncoder().encode(`${line}\n`));
    setLine("");
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4">
      <div className="flex h-[85vh] w-full max-w-5xl flex-col rounded-lg border bg-card shadow-xl">
        <div className="flex items-center justify-between gap-2 border-b px-3 py-2">
          <div className="text-sm font-medium">
            Console — {title} <Badge variant="outline">{status}</Badge>
          </div>
          <Button size="sm" variant="outline" onClick={onClose}>
            Close console
          </Button>
        </div>
        <div className="flex-1 overflow-auto bg-black p-2 font-mono text-xs text-green-200">
          <pre className="whitespace-pre-wrap break-words">{out || "(no output yet)"}</pre>
          <div ref={bottomRef} />
        </div>
        <div className="flex items-center gap-2 border-t p-2">
          <Input
            autoFocus
            value={line}
            onChange={(e) => setLine(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                sendLine();
              }
            }}
            placeholder="Type a command and press Enter"
            className="font-mono"
          />
          <Button size="sm" onClick={sendLine}>
            Send
          </Button>
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              sendRaw(new Uint8Array([0x03]));
              toast.info("sent Ctrl-C byte");
            }}
          >
            Ctrl-C
          </Button>
        </div>
      </div>
    </div>
  );
}
