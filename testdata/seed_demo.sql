INSERT INTO consumers (id, consumer_type, name, address, tariff_id, is_active)
VALUES
    ('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaa1', 'legal',      'ООО «СибТелеком»',   'г. Новосибирск, пр. Карла Маркса, 20', '22222222-2222-4222-8222-222222222201', true),
    ('bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbb1', 'individual', 'Иванов Иван Иванович', 'г. Новосибирск, ул. Ленина, 12',      '11111111-1111-4111-8111-111111111101', true)
ON CONFLICT (id) DO NOTHING;