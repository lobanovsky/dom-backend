ALTER TABLE resident_requests DROP CONSTRAINT resident_requests_channel_check;
ALTER TABLE resident_requests ADD CONSTRAINT resident_requests_channel_check
    CHECK (channel IN ('phone', 'whatsapp', 'telegram', 'max', 'any'));
