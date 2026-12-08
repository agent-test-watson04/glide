/** The browser talks to one origin; Next forwards API calls to the services. */
const service = (port) => `http://127.0.0.1:${port}`;

export default {
  async rewrites() {
    return [
      // Service-to-service endpoints need a token anyway; do not offer them to browsers at all.
      { source: '/api/:service/internal/:path*', destination: '/not-found' },
      { source: '/api/core/:path*', destination: `${service(process.env.CORE_PORT || 8081)}/:path*` },
      { source: '/api/dispatch/:path*', destination: `${service(process.env.DISPATCH_PORT || 8082)}/:path*` }
    ];
  }
};
