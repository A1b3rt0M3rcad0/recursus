INSERT INTO municipality (ibge, uf, name) VALUES
    ('4207304', 'SC', 'R-007 Synthetic Municipality A'),
    ('4305108', 'RS', 'R-007 Synthetic Municipality B')
ON CONFLICT (ibge) DO NOTHING;

INSERT INTO tenant (id, name, municipality_ibge) VALUES
    ('11111111-1111-4111-8111-111111111111', 'R-007 Synthetic Tenant A', '4207304'),
    ('22222222-2222-4222-8222-222222222222', 'R-007 Synthetic Tenant B', '4305108')
ON CONFLICT (id) DO NOTHING;
