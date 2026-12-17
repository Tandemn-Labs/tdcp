SELECT 'CREATE DATABASE resource_map'
WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = 'resource_map') \gexec
