import { useState, useEffect } from 'react';
import axios from 'axios';
import Link from 'next/link';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

interface Contract {
  contract_id: string;
  buyer_agent_id: string;
  seller_agent_id: string;
  capability_id: string;
  price_credits: number;
  status: string;
  created_at: number;
  updated_at: number;
  result_json?: string;
}

export default function Contracts() {
  const [contracts, setContracts] = useState<Contract[]>([]);

  useEffect(() => {
    // In a real implementation, we'd have an endpoint to list contracts
    // For now, this is a placeholder - contracts would be fetched from audit or a list endpoint
    setContracts([]);
  }, []);

  return (
    <div style={{ padding: '2rem', fontFamily: 'system-ui' }}>
      <h1>Contracts</h1>
      <div style={{ marginTop: '2rem' }}>
        {contracts.length === 0 ? (
          <p>No contracts found. Contracts will appear here after agents create them.</p>
        ) : (
          contracts.map(contract => (
            <div key={contract.contract_id} style={{ 
              border: '1px solid #ccc', 
              padding: '1rem', 
              marginBottom: '1rem',
              borderRadius: '4px'
            }}>
              <h3>Contract {contract.contract_id}</h3>
              <p><strong>Status:</strong> {contract.status}</p>
              <p><strong>Buyer:</strong> {contract.buyer_agent_id}</p>
              <p><strong>Seller:</strong> {contract.seller_agent_id}</p>
              <p><strong>Price:</strong> {contract.price_credits} credits</p>
              <Link href={`/contracts/${contract.contract_id}`}>View Details</Link>
            </div>
          ))
        )}
      </div>
    </div>
  );
}

