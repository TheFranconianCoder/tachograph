#!/usr/bin/env node
import net from 'node:net';

const server = net.createServer();
server.listen(0, '127.0.0.1', () => {
    const address = server.address();
    const port = typeof address === 'object' && address ? address.port : 0;
    server.close(() => {
        if (!port) process.exit(1);
        console.log(port);
    });
});
