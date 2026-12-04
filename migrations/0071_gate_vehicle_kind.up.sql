ALTER TABLE gate_vehicle_catalog ADD COLUMN kind TEXT NOT NULL DEFAULT 'car'
    CHECK (kind IN ('car', 'motorcycle', 'foreign_car'));
