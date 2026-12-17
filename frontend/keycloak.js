import Keycloak from './node_modules/keycloak-js/lib/keycloak.js';

const keycloak = new Keycloak({
  url: 'https://cloudspace.example.com',
  realm: 'cloud-storage',
  clientId: 'cloud-storage-frontend',
});

export default keycloak;
