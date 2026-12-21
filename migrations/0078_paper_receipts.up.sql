ALTER TABLE premises ADD COLUMN paper_receipt boolean NOT NULL DEFAULT false;

-- Только дом МР17дом1. Не переносим номера на другие здания.
UPDATE premises p SET paper_receipt=true
FROM buildings b
WHERE p.building_id=b.id AND b.deleted_at IS NULL AND p.deleted_at IS NULL
  AND b.cadastral_number='77:02:0021009:2326'
  AND ((p.kind='apartment' AND p.number IN
    ('18','19','33','34','54','66','70','71','80','81','84','93','96','104','108','115','118','120','122','124','126','140','141'))
    OR (p.kind='parking_space' AND p.number IN
    ('1','8','9','10','13','14','18','43','44','70','102','103','141')));
