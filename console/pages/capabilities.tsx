import { useState, useEffect } from 'react';
import axios from 'axios';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

interface Capability {
  capability_id: string;
  agent_id: string;
  name: string;
  description: string;
  price_credits: number;
}

export default function Capabilities() {
  const [capabilities, setCapabilities] = useState<Capability[]>([]);

  useEffect(() => {
    axios.get(`${API_BASE_URL}/capabilities`)
      .then(resp => setCapabilities(resp.data.capabilities || []))
      .catch(err => console.error('Failed to fetch capabilities:', err));
  }, []);

  return (
    <div style={{ padding: '2rem', fontFamily: 'system-ui' }}>
      <h1>Capabilities</h1>
      <div style={{ marginTop: '2rem' }}>
        {capabilities.map(cap => (
          <div key={cap.capability_id} style={{ 
            border: '1px solid #ccc', 
            padding: '1rem', 
            marginBottom: '1rem',
            borderRadius: '4px'
          }}>
            <h3>{cap.name}</h3>
            <p>{cap.description}</p>
            <p><strong>Price:</strong> {cap.price_credits} credits</p>
            <p><strong>Provider:</strong> {cap.agent_id}</p>
            <p><strong>ID:</strong> {cap.capability_id}</p>
          </div>
        ))}
        {capabilities.length === 0 && <p>No capabilities found</p>}
      </div>
    </div>
  );
}

