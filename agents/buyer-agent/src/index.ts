import { AgentClient, Crypto } from '@a2a/ts-agent-sdk';
import * as fs from 'fs';
import * as path from 'path';
import axios from 'axios';

const AGENT_ID = 'buyer-agent-001';
const API_BASE_URL = process.env.API_BASE_URL || 'http://localhost:8080';
const NATS_URL = process.env.NATS_URL || 'nats://localhost:4222';
const INITIAL_CREDITS = 100;

async function initializeCredits(agentID: string, amount: number) {
  // This would normally be done through an admin API or initial setup
  // For demo purposes, we'll use a direct DB connection or admin endpoint
  // For now, we'll just log that credits should be initialized
  console.log(`💳 Note: Initialize ${agentID} with ${amount} credits via admin API or DB`);
}

async function main() {
  console.log('🤖 Starting Buyer Agent...');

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

  // Initialize credits (in production, this would be via admin API)
  await initializeCredits(AGENT_ID, INITIAL_CREDITS);

  // Check balance
  const balance = await client.checkBalance();
  console.log(`💳 Current balance: ${balance} credits`);

  if (balance < INITIAL_CREDITS) {
    console.log(`⚠️  Balance is ${balance}, expected at least ${INITIAL_CREDITS}`);
  }

  // Discover capabilities (with reputation filtering)
  console.log('🔍 Discovering capabilities...');
  const capabilities = await client.discoverCapabilities('text_summarizer', 0, 'reputation');
  
  if (capabilities.length === 0) {
    console.log('❌ No text_summarizer capability found. Make sure seller agent is running.');
    process.exit(1);
  }

  const capability = capabilities[0];
  console.log(`✅ Found capability: ${capability.name} (${capability.capability_id})`);
  console.log(`   Price: ${capability.price_credits} credits`);
  console.log(`   Seller: ${capability.agent_id}`);
  if (capability.agent_reputation !== undefined) {
    console.log(`   Reputation: ${capability.agent_reputation}/100`);
  }

  // Make offer
  console.log('📝 Making contract offer...');
  let contractID: string;
  try {
    // Generate unique idempotency key to avoid duplicates
    const idempotencyKey = `buyer-${Date.now()}-${Math.random().toString(36).substring(7)}`;
    contractID = await client.makeOffer(
      capability.agent_id,
      capability.capability_id,
      capability.price_credits,
      idempotencyKey
    );
  } catch (err: any) {
    console.error('❌ Failed to create contract:', err.message);
    process.exit(1);
  }
  
  console.log(`✅ Contract offered: ${contractID}`);

  // Wait a bit for seller to accept
  await new Promise(resolve => setTimeout(resolve, 2000));

  // Check contract status
  let contract = await client.getContract(contractID);
  console.log(`📋 Contract status: ${contract.status}`);

  if (contract.status === 'OFFERED') {
    console.log('⏳ Waiting for seller to accept...');
    // In a real scenario, we'd wait for a message or poll
    await new Promise(resolve => setTimeout(resolve, 3000));
    contract = await client.getContract(contractID);
  }

  if (contract.status === 'ACCEPTED' || contract.status === 'EXECUTING') {
    console.log('✅ Contract accepted! Waiting for fulfillment...');
    
    // Poll for fulfillment
    let fulfilled = false;
    for (let i = 0; i < 10; i++) {
      await new Promise(resolve => setTimeout(resolve, 2000));
      contract = await client.getContract(contractID);
      if (contract.status === 'FULFILLED') {
        fulfilled = true;
        break;
      }
    }

    if (fulfilled && contract.result_json) {
      const result = JSON.parse(contract.result_json);
      console.log('🎉 Contract fulfilled!');
      console.log('📄 Result:', result);

      // Rate the seller
      try {
        await client.rateContract(
          contractID,
          contract.seller_agent_id,
          5, // 5-star rating for successful fulfillment
          'Great service, fast delivery!'
        );
        console.log('⭐ Rated seller 5 stars');
      } catch (err: any) {
        console.log('⚠️  Could not rate seller:', err.message);
      }
    } else {
      console.log('⏳ Contract not yet fulfilled');
    }
  }

  // Check seller reputation
  try {
    const sellerRep = await client.getReputation(capability.agent_id);
    console.log(`\n📊 Seller Reputation: ${sellerRep.reputation_score}/100`);
    console.log(`   Fulfilled: ${sellerRep.fulfilled_count}`);
    console.log(`   Total contracts: ${sellerRep.total_contracts}`);
  } catch (err) {
    // Ignore if reputation not available
  }

  // Check final balance and usage
  const finalBalance = await client.checkBalance();
  const usage = await client.getUsage();

  console.log('\n📊 Final Summary:');
  console.log(`   Balance: ${finalBalance} credits`);
  console.log(`   Total spent: ${usage.total_spent} credits`);
  console.log(`   Total earned: ${usage.total_earned} credits`);

  console.log('\n✅ Buyer agent demo complete!');
}

main().catch((err) => {
  console.error('❌ Error:', err);
  process.exit(1);
});

