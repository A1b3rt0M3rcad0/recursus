INSERT INTO municipality (ibge, uf, name)
VALUES ('4207304', 'SC', 'R-020 Synthetic Municipality')
ON CONFLICT (ibge) DO NOTHING;
