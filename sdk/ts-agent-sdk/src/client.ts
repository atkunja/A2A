import axios, { AxiosInstance } from 'axios';
import { Crypto, KeyPair } from './crypto';
import { Messaging, SignedEnvelope } from './messaging';

export interface Capability {
  capability_id: string;
  agent_id: string;
  name: string;
  description: string;
  input_schema: string;
  output_schema: string;
  price_credits: number;
  created_at: number;
  agent_reputation?: number;
}

export interface Reputation {
  reputation_score: number;
  fulfilled_count: number;
  disputed_count: number;
  cancelled_count: number;
  total_contracts: number;
  avg_latency_seconds: number;
}

export interface Contract {
  contract_id: string;
  buyer_agent_id: string;
  seller_agent_id: string;
  capability_id: string;
  price_credits: number;
  status: string;
  idempotency_key?: string;
  created_at: number;
  updated_at: number;
  result_json?: string;
}

export interface Balance {
  balance: number;
}

export interface Usage {
  entries: Array<{
    entry_id: string;
    agent_id: string;
    contract_id: string;
    amount: number;
    type: string;
    created_at: number;
  }>;
  total_spent: number;
  total_earned: number;
}

export class AgentClient {
  private http: AxiosInstance;
  private keyPair: KeyPair;
  private agentID: string;
  private messaging: Messaging;

  constructor(baseURL: string, keyPair: KeyPair, agentID: string) {
    this.http = axios.create({
      baseURL,
      headers: {
        'Content-Type': 'application/json',
      },
    });
    this.keyPair = keyPair;
    this.agentID = agentID;
    this.messaging = new Messaging(keyPair, agentID);
  }

  async registerAgent(): Promise<void> {
    await this.http.post('/agents/register', {
      agent_id: this.agentID,
      public_key: this.keyPair.publicKey.toString('base64'),
    });
  }

  async registerCapability(
    name: string,
    description: string,
    inputSchema: string,
    outputSchema: string,
    priceCredits: number
  ): Promise<string> {
    const resp = await this.http.post('/capabilities', {
      agent_id: this.agentID,
      name,
      description,
      input_schema: inputSchema,
      output_schema: outputSchema,
      price_credits: priceCredits,
    });
    return resp.data.capability_id;
  }

  async discoverCapabilities(
    query?: string,
    minReputation?: number,
    sortBy?: 'reputation' | 'price' | 'created_at'
  ): Promise<Capability[]> {
    const params: any = {};
    if (query) params.query = query;
    if (minReputation !== undefined) params.min_reputation = minReputation;
    if (sortBy) params.sort_by = sortBy;
    const resp = await this.http.get('/capabilities', { params });
    return resp.data.capabilities || [];
  }

  async getCapability(capabilityID: string): Promise<Capability> {
    const resp = await this.http.get(`/capabilities/${capabilityID}`);
    return resp.data.capability;
  }

  async makeOffer(
    sellerAgentID: string,
    capabilityID: string,
    priceCredits: number,
    idempotencyKey?: string
  ): Promise<string> {
    const resp = await this.http.post('/contracts/offer', {
      buyer_agent_id: this.agentID,
      seller_agent_id: sellerAgentID,
      capability_id: capabilityID,
      price_credits: priceCredits,
      idempotency_key: idempotencyKey,
    });
    return resp.data.contract_id;
  }

  async acceptContract(contractID: string): Promise<void> {
    await this.http.post(`/contracts/${contractID}/accept`, {
      agent_id: this.agentID,
    });
  }

  async rejectContract(contractID: string): Promise<void> {
    await this.http.post(`/contracts/${contractID}/reject`, {
      agent_id: this.agentID,
    });
  }

  async fulfillContract(
    contractID: string,
    resultJSON: string,
    idempotencyKey?: string
  ): Promise<void> {
    await this.http.post(`/contracts/${contractID}/fulfill`, {
      agent_id: this.agentID,
      result_json: resultJSON,
      idempotency_key: idempotencyKey,
    });
  }

  async getContract(contractID: string): Promise<Contract> {
    const resp = await this.http.get(`/contracts/${contractID}`);
    return resp.data.contract;
  }

  async listContracts(agentID?: string, status?: string, limit?: number): Promise<Contract[]> {
    const params: any = {};
    if (agentID) params.agent_id = agentID;
    if (status) params.status = status;
    if (limit) params.limit = limit;
    const resp = await this.http.get('/contracts', { params });
    return resp.data.contracts || [];
  }

  async checkBalance(): Promise<number> {
    const resp = await this.http.get(`/billing/balance/${this.agentID}`);
    return resp.data.balance;
  }

  async getUsage(fromTimestamp?: number, toTimestamp?: number): Promise<Usage> {
    const params: any = {};
    if (fromTimestamp) params.from = fromTimestamp;
    if (toTimestamp) params.to = toTimestamp;
    const resp = await this.http.get(`/billing/usage/${this.agentID}`, { params });
    return resp.data;
  }

  async getReputation(agentID?: string): Promise<Reputation> {
    const targetID = agentID || this.agentID;
    const resp = await this.http.get(`/reputation/${targetID}`);
    return resp.data;
  }

  async rateContract(
    contractID: string,
    ratedAgentID: string,
    rating: number,
    comment?: string
  ): Promise<void> {
    await this.http.post('/reputation/rate', {
      contract_id: contractID,
      rater_agent_id: this.agentID,
      rated_agent_id: ratedAgentID,
      rating,
      comment,
    });
  }

  getMessaging(): Messaging {
    return this.messaging;
  }
}

