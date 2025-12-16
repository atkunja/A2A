import { useState, useEffect } from 'react';
import axios from 'axios';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

interface Agent {
  agent_id: string;
  balance: number;
}

export default function Agents() {
  const [agents, setAgents] = useState<Agent[]>([]);

  useEffect(() => {
    // In a real implementation, we'd have an endpoint to list all agents
    // For now, we'll show a placeholder
    setAgents([
      { agent_id: 'buyer-agent-001', balance: 0 },
      { agent_id: 'seller-agent-001', balance: 0 },
    ]);
  }, []);

  const fetchBalance = async (agentID: string) => {
    try {
      const resp = await axios.get(`${API_BASE_URL}/billing/balance/${agentID}`);
      return resp.data.balance;
    } catch (err) {
      return 0;
    }
  };

  useEffect(() => {
    agents.forEach(async (agent) => {
      const balance = await fetchBalance(agent.agent_id);
      setAgents(prev => prev.map(a => 
        a.agent_id === agent.agent_id ? { ...a, balance } : a
      ));
    });
  }, []);

  return (
    <div style={{ padding: '2rem', fontFamily: 'system-ui' }}>
      <h1>Agents & Balances</h1>
      <table style={{ marginTop: '2rem', borderCollapse: 'collapse', width: '100%' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid #ccc' }}>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Agent ID</th>
            <th style={{ padding: '0.5rem', textAlign: 'right' }}>Balance (credits)</th>
          </tr>
        </thead>
        <tbody>
          {agents.map(agent => (
            <tr key={agent.agent_id} style={{ borderBottom: '1px solid #eee' }}>
              <td style={{ padding: '0.5rem' }}>{agent.agent_id}</td>
              <td style={{ padding: '0.5rem', textAlign: 'right' }}>{agent.balance}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

