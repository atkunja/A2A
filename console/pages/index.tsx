import { useState, useEffect } from 'react';
import Link from 'next/link';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

export default function Home() {
  return (
    <div style={{ padding: '2rem', fontFamily: 'system-ui' }}>
      <h1>A2A Coordination Kernel</h1>
      <nav style={{ marginTop: '2rem', display: 'flex', gap: '1rem' }}>
        <Link href="/agents">Agents & Balances</Link>
        <Link href="/capabilities">Capabilities</Link>
        <Link href="/contracts">Contracts</Link>
        <Link href="/audit">Audit Log</Link>
      </nav>
    </div>
  );
}

