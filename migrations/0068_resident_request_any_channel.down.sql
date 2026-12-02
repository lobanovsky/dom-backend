ALTER TABLE resident_requests DROP CONSTRAINT resident_requests_channel_check;
UPDATE resident_requests SET channel = 'phone' WHERE channel = 'any';
ALTER TABLE resident_requests ADD CONSTRAINT resident_requests_channel_check
    CHECK (channel IN ('phone', 'whatsapp', 'telegram', 'max'));
