import { Crypto, KeyPair } from './crypto';
import { connect, NatsConnection, JSONCodec, Subscription } from 'nats';

export interface SignedEnvelope {
  agent_id: string;
  public_key: string;
  timestamp: number;
  nonce: string;
  message_type: string;
  payload: string;
  signature: string;
}

export class Messaging {
  private nc: NatsConnection | null = null;
  private keyPair: KeyPair;
  private agentID: string;
  private codec = JSONCodec();

  constructor(keyPair: KeyPair, agentID: string) {
    this.keyPair = keyPair;
    this.agentID = agentID;
  }

  async connect(natsURL: string = 'nats://localhost:4222'): Promise<void> {
    this.nc = await connect({ servers: natsURL });
  }

  async disconnect(): Promise<void> {
    if (this.nc) {
      await this.nc.close();
      this.nc = null;
    }
  }

  createSignedEnvelope(messageType: string, payload: any): SignedEnvelope {
    const timestamp = Date.now();
    const nonce = this.generateNonce();
    const payloadStr = JSON.stringify(payload);
    const message = Buffer.from(JSON.stringify({
      agent_id: this.agentID,
      timestamp,
      nonce,
      message_type: messageType,
      payload: payloadStr,
    }));

    const signature = Crypto.sign(this.keyPair.privateKey, message, this.keyPair.privateKeyFull);

    return {
      agent_id: this.agentID,
      public_key: this.keyPair.publicKey.toString('base64'),
      timestamp,
      nonce,
      message_type: messageType,
      payload: payloadStr,
      signature: signature.toString('base64'),
    };
  }

  async publish(subject: string, envelope: SignedEnvelope): Promise<void> {
    if (!this.nc) {
      throw new Error('Not connected to NATS');
    }
    await this.nc.publish(subject, this.codec.encode(envelope));
  }

  async subscribe(subject: string, callback: (envelope: SignedEnvelope) => void): Promise<Subscription> {
    if (!this.nc) {
      throw new Error('Not connected to NATS');
    }
    const sub = this.nc.subscribe(subject);
    (async () => {
      for await (const msg of sub) {
        try {
          const envelope = this.codec.decode(msg.data) as SignedEnvelope;
          callback(envelope);
        } catch (err) {
          console.error('Error processing message:', err);
        }
      }
    })();
    return sub;
  }

  subscribeToInbox(callback: (envelope: SignedEnvelope) => void): Promise<Subscription> {
    return this.subscribe(`agent.inbox.${this.agentID}`, callback);
  }

  private generateNonce(): string {
    const crypto = require('crypto');
    return crypto.randomBytes(16).toString('hex');
  }
}

