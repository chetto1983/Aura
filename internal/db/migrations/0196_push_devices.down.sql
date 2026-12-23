-- Reverse 0196: each device subscribes again at its next start once the tables are back.
DROP FUNCTION IF EXISTS aura.push_claim_endpoint(bytea);
DROP TABLE IF EXISTS aura.push_devices;
DROP TABLE IF EXISTS aura.push_keys;
