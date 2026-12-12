ALTER TABLE families ADD COLUMN calendar_color TEXT NOT NULL DEFAULT '#fffcc4'
    CHECK (calendar_color ~ '^#[0-9a-fA-F]{6}$');
ALTER TABLE member_calendars ADD COLUMN color TEXT NOT NULL DEFAULT '#aadcff'
    CHECK (color ~ '^#[0-9a-fA-F]{6}$');

-- Assign existing calendars distinct shades within each family, cycling for large families.
WITH ranked AS (
    SELECT id, row_number() OVER (PARTITION BY family_id ORDER BY id) AS n
    FROM member_calendars
)
UPDATE member_calendars c
SET color = (ARRAY['#aadcff','#d8edc2','#ffcedb','#d9d1ef','#ffdbba','#bceee4','#ffdbda'])[1 + (r.n - 1) % 7]
FROM ranked r WHERE r.id = c.id;
