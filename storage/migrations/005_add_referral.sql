-- CTWA ad referral as JSON (json.Marshal of ReferralInfo); SQL NULL when the message has none.
-- Nullable and unindexed: older images ignore it (their INSERTs name their columns).
ALTER TABLE messages ADD COLUMN referral TEXT;
