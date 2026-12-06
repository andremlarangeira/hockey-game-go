import { existsSync } from 'node:fs';

const CANDIDATES = [
    '/usr/bin/google-chrome-stable',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
];

export function resolveChromePath() {
    const envPath = process.env.CHROME_PATH?.trim();
    if (envPath) {
        return envPath;
    }
    for (const candidate of CANDIDATES) {
        if (existsSync(candidate)) {
            return candidate;
        }
    }
    throw new Error(
        `Nenhum binário Chrome/Chromium encontrado. Defina CHROME_PATH (tentados: ${CANDIDATES.join(', ')}).`,
    );
}
