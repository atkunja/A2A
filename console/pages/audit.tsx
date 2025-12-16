import { useState, useEffect } from 'react';
import axios from 'axios';

const API_BASE_URL = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

interface AuditEvent {
  event_id: string;
  created_at: number;
  actor_type: string;
  actor_id: string;
  entity_type: string;
  entity_id: string;
  event_type: string;
  payload_json: string;
}

export default function Audit() {
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [entityType, setEntityType] = useState('');
  const [entityID, setEntityID] = useState('');

  const fetchEvents = async () => {
    try {
      const params: any = {};
      if (entityType) params.entity_type = entityType;
      if (entityID) params.entity_id = entityID;
      const resp = await axios.get(`${API_BASE_URL}/audit`, { params });
      setEvents(resp.data.events || []);
    } catch (err) {
      console.error('Failed to fetch audit events:', err);
    }
  };

  useEffect(() => {
    fetchEvents();
  }, []);

  return (
    <div style={{ padding: '2rem', fontFamily: 'system-ui' }}>
      <h1>Audit Log</h1>
      <div style={{ marginTop: '2rem', marginBottom: '2rem' }}>
        <input
          type="text"
          placeholder="Entity Type (e.g., contract)"
          value={entityType}
          onChange={(e) => setEntityType(e.target.value)}
          style={{ padding: '0.5rem', marginRight: '0.5rem' }}
        />
        <input
          type="text"
          placeholder="Entity ID"
          value={entityID}
          onChange={(e) => setEntityID(e.target.value)}
          style={{ padding: '0.5rem', marginRight: '0.5rem' }}
        />
        <button onClick={fetchEvents} style={{ padding: '0.5rem 1rem' }}>
          Filter
        </button>
      </div>
      <table style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ borderBottom: '2px solid #ccc' }}>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Time</th>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Actor</th>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Entity</th>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Event</th>
            <th style={{ padding: '0.5rem', textAlign: 'left' }}>Payload</th>
          </tr>
        </thead>
        <tbody>
          {events.map(event => (
            <tr key={event.event_id} style={{ borderBottom: '1px solid #eee' }}>
              <td style={{ padding: '0.5rem' }}>
                {new Date(event.created_at * 1000).toLocaleString()}
              </td>
              <td style={{ padding: '0.5rem' }}>
                {event.actor_type}:{event.actor_id}
              </td>
              <td style={{ padding: '0.5rem' }}>
                {event.entity_type}:{event.entity_id}
              </td>
              <td style={{ padding: '0.5rem' }}>{event.event_type}</td>
              <td style={{ padding: '0.5rem', fontSize: '0.9em', maxWidth: '300px', overflow: 'hidden' }}>
                {event.payload_json}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {events.length === 0 && <p style={{ marginTop: '2rem' }}>No audit events found</p>}
    </div>
  );
}

