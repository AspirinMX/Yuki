import { getWsBaseUrl } from '@/lib/api/client';
import { yukiApi } from '@/lib/api/yuki';
import type { WSEnvelope } from '@/lib/types/api';

export type WsConnectionState = 'disconnected' | 'connecting' | 'connected' | 'reconnecting';

interface WsClientCallbacks {
  onEvent: (event: WSEnvelope) => void;
  onStateChange: (state: WsConnectionState) => void;
  onReconnected?: () => void;
}

export class YukiWsClient {
  private ws: WebSocket | null = null;
  private callbacks: WsClientCallbacks;
  private stopped = true;
  private hasConnectedOnce = false;
  private retryAttempt = 0;
  private reconnectTimer: ReturnType<typeof setTimeout> | null = null;
  private pingTimer: ReturnType<typeof setInterval> | null = null;

  constructor(callbacks: WsClientCallbacks) {
    this.callbacks = callbacks;
  }

  start(): void {
    if (!this.stopped) return;
    this.stopped = false;
    this.retryAttempt = 0;
    void this.connect();
  }

  stop(): void {
    this.stopped = true;
    this.clearTimers();
    if (this.ws) {
      try {
        this.ws.close(1000, 'client_stop');
      } catch {
        // ignore
      }
      this.ws = null;
    }
    this.callbacks.onStateChange('disconnected');
  }

  sendAckRead(assistantId: string, lastReadSeq: number): void {
    if (!this.ws || this.ws.readyState !== WebSocket.OPEN) return;
    try {
      this.ws.send(
        JSON.stringify({
          type: 'ack_read',
          data: { assistant_id: assistantId, last_read_seq: lastReadSeq },
        }),
      );
    } catch {
      // ignore
    }
  }

  private clearTimers(): void {
    if (this.reconnectTimer) {
      clearTimeout(this.reconnectTimer);
      this.reconnectTimer = null;
    }
    if (this.pingTimer) {
      clearInterval(this.pingTimer);
      this.pingTimer = null;
    }
  }

  private async connect(): Promise<void> {
    if (this.stopped) return;
    this.clearTimers();
    this.callbacks.onStateChange(this.hasConnectedOnce ? 'reconnecting' : 'connecting');

    let ticket: string;
    try {
      const issued = await yukiApi.issueWsTicket();
      ticket = issued.ticket;
    } catch {
      this.scheduleReconnect();
      return;
    }

    if (this.stopped) return;

    const url = `${getWsBaseUrl()}/api/v1/ws?ticket=${encodeURIComponent(ticket)}`;
    const socket = new WebSocket(url);
    this.ws = socket;

    socket.onopen = () => {
      if (this.stopped || this.ws !== socket) {
        socket.close();
        return;
      }
      const wasReconnect = this.hasConnectedOnce;
      this.hasConnectedOnce = true;
      this.retryAttempt = 0;
      this.callbacks.onStateChange('connected');
      this.startHeartbeat();
      if (wasReconnect) {
        this.callbacks.onReconnected?.();
      }
    };

    socket.onmessage = (msgEvent) => {
      if (typeof msgEvent.data !== 'string') return;
      try {
        const parsed = JSON.parse(msgEvent.data) as WSEnvelope;
        if (parsed.type === 'pong') return;
        this.callbacks.onEvent(parsed);
      } catch {
        // ignore malformed frames
      }
    };

    socket.onerror = () => {
      // onclose handles reconnect
    };

    socket.onclose = () => {
      if (this.ws === socket) {
        this.ws = null;
      }
      this.clearTimers();
      if (!this.stopped) {
        this.scheduleReconnect();
      }
    };
  }

  private startHeartbeat(): void {
    if (this.pingTimer) clearInterval(this.pingTimer);
    this.pingTimer = setInterval(() => {
      if (this.ws && this.ws.readyState === WebSocket.OPEN) {
        try {
          this.ws.send(JSON.stringify({ type: 'ping', data: {} }));
        } catch {
          // ignore
        }
      }
    }, 25_000);
  }

  private scheduleReconnect(): void {
    if (this.stopped) return;
    this.callbacks.onStateChange('reconnecting');
    const delayMs = Math.min(15_000, 1000 * Math.pow(1.7, this.retryAttempt));
    this.retryAttempt += 1;
    this.reconnectTimer = setTimeout(() => {
      void this.connect();
    }, delayMs);
  }
}
