import { AgentClient, Crypto } from '@a2a/ts-agent-sdk';
import * as fs from 'fs';
import * as path from 'path';

const AGENT_ID = 'seller-agent-001';
const API_BASE_URL = process.env.API_BASE_URL || 'http://localhost:8080';
const NATS_URL = process.env.NATS_URL || 'nats://localhost:4222';

async function main() {
  console.log('🤖 Starting Seller Agent...');

  // Load or generate keypair
  const keysDir = path.join(__dirname, '../keys');
  let keyPair;
  try {
    keyPair = Crypto.loadKeyPair(AGENT_ID, keysDir);
    console.log('✅ Loaded existing keypair');
  } catch {
    keyPair = Crypto.generateKeyPair();
    Crypto.saveKeyPair(keyPair, AGENT_ID, keysDir);
    console.log('✅ Generated new keypair');
  }

  // Create client
  const client = new AgentClient(API_BASE_URL, keyPair, AGENT_ID);

  // Register agent
  try {
    await client.registerAgent();
    console.log('✅ Agent registered');
  } catch (err: any) {
    if (!err.response || err.response.status !== 500) {
      console.log('✅ Agent already registered');
    } else {
      throw err;
    }
  }

  // Register capability
  const inputSchema = JSON.stringify({
    type: 'object',
    properties: {
      text: { type: 'string' },
    },
    required: ['text'],
  });

  const outputSchema = JSON.stringify({
    type: 'object',
    properties: {
      summary: { type: 'string' },
      word_count: { type: 'number' },
    },
  });

  let capabilityID: string;
  try {
    capabilityID = await client.registerCapability(
      'text_summarizer',
      'Summarizes text into a concise summary',
      inputSchema,
      outputSchema,
      10 // 10 credits
    );
    console.log(`✅ Capability registered: ${capabilityID}`);
  } catch (err: any) {
    // If capability already exists, discover it
    const capabilities = await client.discoverCapabilities('text_summarizer');
    if (capabilities.length > 0) {
      capabilityID = capabilities[0].capability_id;
      console.log(`✅ Using existing capability: ${capabilityID}`);
    } else {
      throw err;
    }
  }

  // Connect to NATS for contract events
  const messaging = client.getMessaging();
  await messaging.connect(NATS_URL);
  console.log('✅ Connected to NATS');

  // Auto-accept and fulfill contracts
  const processContracts = async () => {
    console.log('🔄 Starting contract processor...');
    
    setInterval(async () => {
      try {
        // Get all OFFERED contracts for this seller
        const contracts = await client.listContracts(AGENT_ID, 'OFFERED', 10);
        
        for (const contract of contracts) {
          console.log(`📋 Found contract ${contract.contract_id} - accepting...`);
          
          try {
            // Accept the contract
            await client.acceptContract(contract.contract_id);
            console.log(`✅ Accepted contract ${contract.contract_id}`);
            
            // Get capability details to understand what to do
            const capability = await client.getCapability(contract.capability_id);
            
            // For text_summarizer, create a mock summary
            if (capability.name === 'text_summarizer') {
              // In a real implementation, we'd get input from the contract
              // For demo, we'll create a simple summary
              const result = {
                summary: 'This is a demo summary of the provided text. In a real implementation, this would process the actual input text.',
                word_count: 15,
                processed_at: new Date().toISOString(),
              };
              
              // Fulfill the contract
              await client.fulfillContract(
                contract.contract_id,
                JSON.stringify(result)
              );
              console.log(`🎉 Fulfilled contract ${contract.contract_id}`);
            } else {
              console.log(`⚠️  Unknown capability type: ${capability.name}`);
            }
          } catch (err: any) {
            console.error(`❌ Error processing contract ${contract.contract_id}:`, err.message);
          }
        }
        
        // Also check for ACCEPTED contracts that need fulfillment
        const acceptedContracts = await client.listContracts(AGENT_ID, 'ACCEPTED', 10);
        for (const contract of acceptedContracts) {
          console.log(`📋 Processing accepted contract ${contract.contract_id}...`);
          try {
            const capability = await client.getCapability(contract.capability_id);
            if (capability.name === 'text_summarizer') {
              const result = {
                summary: 'This is a demo summary of the provided text.',
                word_count: 10,
                processed_at: new Date().toISOString(),
              };
              await client.fulfillContract(
                contract.contract_id,
                JSON.stringify(result)
              );
              console.log(`🎉 Fulfilled contract ${contract.contract_id}`);
            }
          } catch (err: any) {
            console.error(`❌ Error fulfilling contract ${contract.contract_id}:`, err.message);
          }
        }
      } catch (err) {
        console.error('Error polling contracts:', err);
      }
    }, 3000); // Poll every 3 seconds
  };

  // Check and display reputation
  try {
    const reputation = await client.getReputation();
    console.log(`\n⭐ Current Reputation: ${reputation.reputation_score}/100`);
    console.log(`   Fulfilled contracts: ${reputation.fulfilled_count}`);
    console.log(`   Total contracts: ${reputation.total_contracts}`);
  } catch (err) {
    console.log('   Reputation: 50/100 (default)');
  }

  console.log('\n✅ Seller agent ready and listening for contracts...');
  console.log(`   Agent ID: ${AGENT_ID}`);
  console.log(`   Capability ID: ${capabilityID}`);
  console.log(`   Price: 10 credits`);
  console.log('\n💡 To test: Run the buyer agent to create a contract');

  // Start processing contracts
  processContracts();

  // Keep running
  process.on('SIGINT', async () => {
    console.log('\n👋 Shutting down...');
    await messaging.disconnect();
    process.exit(0);
  });
}

main().catch((err) => {
  console.error('❌ Error:', err);
  process.exit(1);
});

