import { chromium } from '@playwright/test';
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { resolveChromePath } from './chromePath.mjs';
const base = process.env.APP_URL || 'http://127.0.0.1:8000';
const demoEmail = process.env.HOCKEY_DEMO_EMAIL || 'demo@naquadra.test';
const demoPassword = process.env.HOCKEY_DEMO_PASSWORD;
if (!demoPassword) {
    throw new Error(
        'Defina HOCKEY_DEMO_PASSWORD com a senha da conta demo antes de rodar o teste E2E.',
    );
}
const shots = process.env.SCREENSHOT_DIR || '../hockey-times-shots';
mkdirSync(shots, { recursive: true });
const browser = await chromium.launch({
    executablePath: resolveChromePath(),
    headless: true,
    args: ['--no-sandbox'],
});
try {
    const page = await browser.newPage({
        viewport: { width: 844, height: 390 },
    });
    page.setDefaultTimeout(6000);
    const errors = [];
    await page.addInitScript(() => {
        window.testBeeps = [];
        window.testSounds = [];
        const rawBufferUrls = new WeakMap();
        const decodedBufferUrls = new WeakMap();

        const baseFetch = window.fetch.bind(window);
        window.fetch = async (input, init) => {
            const response = await baseFetch(input, init);
            const rawUrl =
                typeof input === 'string'
                    ? input
                    : input instanceof Request
                      ? input.url
                      : String(input);
            let pathname = '';
            try {
                pathname = new URL(rawUrl, window.location.origin).pathname;
            } catch {
                pathname = rawUrl;
            }
            if (pathname.startsWith('/sons/')) {
                const origArrayBuffer = response.arrayBuffer.bind(response);
                response.arrayBuffer = async () => {
                    const buf = await origArrayBuffer();
                    rawBufferUrls.set(buf, pathname);
                    return buf;
                };
            }
            return response;
        };

        const baseSlice = ArrayBuffer.prototype.slice;
        ArrayBuffer.prototype.slice = function (...args) {
            const copy = baseSlice.apply(this, args);
            const url = rawBufferUrls.get(this);
            if (url) rawBufferUrls.set(copy, url);
            return copy;
        };

        const BaseAudioContext = window.AudioContext;
        window.AudioContext = class extends BaseAudioContext {
            createOscillator() {
                const oscillator = super.createOscillator();
                const setValue = oscillator.frequency.setValueAtTime.bind(
                    oscillator.frequency,
                );
                oscillator.frequency.setValueAtTime = (frequency, ...args) => {
                    if (frequency === 880) window.testBeeps.push(frequency);
                    return setValue(frequency, ...args);
                };
                return oscillator;
            }
            async decodeAudioData(audioData, ...rest) {
                const url = rawBufferUrls.get(audioData);
                const decoded = await super.decodeAudioData(audioData, ...rest);
                if (url && decoded) decodedBufferUrls.set(decoded, url);
                return decoded;
            }
            createBufferSource() {
                const source = super.createBufferSource();
                const baseStart = source.start.bind(source);
                source.start = (...args) => {
                    const url = source.buffer
                        ? decodedBufferUrls.get(source.buffer)
                        : undefined;
                    if (url) window.testSounds.push(url);
                    return baseStart(...args);
                };
                return source;
            }
        };
        const BaseAudio = window.Audio;
        window.Audio = class extends BaseAudio {
            play() {
                window.testSounds.push(new URL(this.src).pathname);
                return super.play();
            }
        };
    });
    page.on('pageerror', (error) => errors.push(error.message));
    await page.goto(`${base}/login`);
    await page.locator('#email').fill(demoEmail);
    await page.locator('#password').fill(demoPassword);
    await page.locator('[data-test="entrar"]').click();
    await page.waitForURL('**/jogadores');
    assert.equal(await page.locator('[data-player-id]').count(), 16);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.screenshot({
        path: `${shots}/05-jogadores-compactos-celular.png`,
        fullPage: true,
    });
    const firstPresence = page
        .locator('[data-player-id] input[type="checkbox"]')
        .first();
    const previousPresence = await firstPresence.isChecked();
    const presenceResponse = page.waitForResponse(
        (response) =>
            response.url().endsWith('/jogadores/presenca/sincronizar') &&
            response.request().method() === 'POST' &&
            response.status() === 200,
    );
    await firstPresence.click();
    await presenceResponse;
    assert.equal(
        await page
            .locator('[data-player-id] input[type="checkbox"]')
            .first()
            .isChecked(),
        !previousPresence,
    );
    const restorePresence = page.waitForResponse(
        (response) =>
            response.url().endsWith('/jogadores/presenca/sincronizar') &&
            response.request().method() === 'POST' &&
            response.status() === 200,
    );
    await page
        .locator('[data-player-id] input[type="checkbox"]')
        .first()
        .click();
    await restorePresence;
    assert.equal(
        await page
            .locator('[data-player-id] input[type="checkbox"]')
            .first()
            .isChecked(),
        previousPresence,
    );
    assert.equal(await page.locator('[data-player-id] svg').count(), 32);
    await page.screenshot({
        path: `${shots}/01-jogadores-celular.png`,
        fullPage: true,
    });
    await page.goto(`${base}/sorteio`);
    const drawResponse = page.waitForResponse(
        (response) =>
            response.url() === `${base}/sorteio` &&
            response.request().method() === 'POST',
    );
    await page.locator('[data-test="sortear"]').click();
    await drawResponse;
    await page.waitForTimeout(300);
    const drawIds = await page
        .locator('[data-player-id]')
        .evaluateAll((nodes) =>
            nodes.map((node) => Number(node.dataset.playerId)),
        );
    assert.equal(drawIds.length, 14);
    assert.equal(
        new Set(drawIds).size,
        14,
        'Cada presente deve entrar exatamente uma vez',
    );
    const lastReserve = page.locator('.cursor-grab').last();
    await lastReserve.scrollIntoViewIfNeeded();
    const layout = await page.evaluate(() => {
        const reserve = [
            ...document.querySelectorAll(
                '[data-test="reservas"] [data-player-id]',
            ),
        ].at(-1);
        const button = document.querySelector(
            '[data-test="iniciar-partida"]',
        ).parentElement;
        const nav = document.querySelector('nav.fixed');
        return {
            reserveBottom: reserve.getBoundingClientRect().bottom,
            barTop: button.getBoundingClientRect().top,
            barBottom: button.getBoundingClientRect().bottom,
            barPosition: getComputedStyle(button).position,
            navigationTop: nav.getBoundingClientRect().top,
            navigationPosition: getComputedStyle(nav).position,
        };
    });
    assert.equal(layout.barPosition, 'sticky');
    assert.equal(layout.navigationPosition, 'fixed');
    assert.ok(
        layout.reserveBottom <= layout.barTop,
        'A barra de preparar partida não pode cobrir o último reserva',
    );
    assert.ok(
        layout.barBottom <= layout.navigationTop,
        'A barra não pode ficar coberta pela navegação no final da página',
    );
    await page.screenshot({ path: `${shots}/02-sorteio-viewport.png` });
    await page.evaluate(() => window.scrollTo({ top: 0, behavior: 'instant' }));
    await page.screenshot({
        path: `${shots}/02-sorteio-celular.png`,
        fullPage: true,
    });
    await page.locator('[data-test="iniciar-partida"]').click();
    await page.waitForURL('**/partida');
    await page.getByRole('button', { name: 'Confirmar equipes' }).waitFor();
    await page.getByRole('button', { name: 'Confirmar equipes' }).click();
    await page.locator('[data-test="minutos"]').fill('2');
    await page.locator('[data-test="contagem"]').fill('5');
    await page
        .getByRole('button', { name: 'Testar som: Início de tempo / partida' })
        .click();
    await page
        .getByRole('button', { name: 'Testar som: Fim de tempo / partida' })
        .click();
    await page.waitForFunction(
        () =>
            window.testSounds.includes('/sons/apito-inicio.wav') &&
            window.testSounds.includes('/sons/buzzer-fim.wav'),
    );
    assert.ok(
        await page.evaluate(() =>
            window.testSounds.includes('/sons/buzzer-fim.wav'),
        ),
        'O fim de período usa o buzzer grave sintetizado',
    );
    await page.locator('[data-test="abrir-placar"]').click();
    await page.locator('[data-test="iniciar-cronometro"]').waitFor();
    assert.equal(
        await page.locator('[data-test="cronometro"]').innerText(),
        '02:00',
        'O cronômetro reflete os 2 minutos configurados antes de iniciar',
    );
    await page.evaluate(() => {
        window.testSounds = [];
    });
    await page.setViewportSize({ width: 844, height: 390 });
    await page.locator('[data-test="iniciar-cronometro"]').click();
    await page.waitForTimeout(6100);
    assert.equal(
        await page.evaluate(() => window.testBeeps.length),
        5,
        'A contagem inicial emite cinco bipes',
    );
    assert.deepEqual(
        await page.evaluate(() => window.testSounds),
        ['/sons/apito-inicio.wav'],
        'A partida toca apenas o apito ao fim da contagem inicial',
    );
    assert.equal(
        await page.locator('[data-test="iniciar-cronometro"]').innerText(),
        'Pausar',
    );
    await page.locator('[data-test="iniciar-cronometro"]').click();
    await page.waitForTimeout(1100);
    assert.equal(
        await page.locator('[data-test="iniciar-cronometro"]').innerText(),
        'Continuar',
    );
    assert.equal(
        await page.locator('[data-test="gol-casa"]').isDisabled(),
        true,
    );
    await page.locator('[data-test="iniciar-cronometro"]').click();
    assert.equal(
        await page.locator('[data-test="gol-casa"]').isEnabled(),
        true,
    );
    await page.locator('[data-test="gol-casa"]').click();
    const scorer = page.locator('[data-scorer-id]').first();
    const scorerId = await scorer.getAttribute('data-scorer-id');
    await page.goto(`${base}/estatisticas`);
    const goalsBefore = Number(
        await page
            .locator(`tbody tr[data-player-id="${scorerId}"] td`)
            .nth(2)
            .innerText(),
    );
    await page.goBack();
    await page.locator('[data-test="gol-casa"]').click();
    await scorer.click();
    const assistant = page.locator('[data-assist-id]').first();
    const assistId = await assistant.getAttribute('data-assist-id');
    await assistant.click();
    assert.equal(
        await page.locator('[data-test="placar-casa"]').innerText(),
        '1',
    );
    assert.notEqual(scorerId, assistId);
    await page.reload();
    assert.equal(
        await page.locator('[data-test="placar-casa"]').innerText(),
        '1',
        'F5 mantém gol',
    );
    assert.equal(
        await page.locator('[data-test="iniciar-cronometro"]').innerText(),
        'Pausar contagem',
        'F5 mantém a contagem pós-gol rodando',
    );
    await page.locator('[data-test="contagem-gol"]').waitFor();
    assert.ok(
        (await page.locator('[data-test="contagem-gol"]').innerText()).includes(
            'APÓS O GOL',
        ),
    );
    // Após F5, uma nova interação libera o áudio nos navegadores mais restritos.
    await page.locator('[data-test="iniciar-cronometro"]').click();
    await page.locator('[data-test="iniciar-cronometro"]').click();
    await page.waitForFunction(
        () =>
            document.querySelector('[data-test="gol-casa"]').disabled === false &&
            window.testSounds.includes('/sons/apito-inicio.wav'),
    );
    assert.equal(
        await page.evaluate(() => window.testSounds.at(-1)),
        '/sons/apito-inicio.wav',
        'O apito toca ao final da contagem regressiva pós-gol',
    );
    const beepsBeforeSecondGoal = await page.evaluate(
        () => window.testBeeps.length,
    );
    await page.locator('[data-test="gol-casa"]').click();
    await page.locator('[data-scorer-id]').last().click();
    await page.locator('[data-test="sem-assistencia"]').click();
    await page.locator('[data-test="contagem-gol"]').waitFor();
    await page.waitForFunction(
        (before) => window.testBeeps.length >= before + 2,
        beepsBeforeSecondGoal,
    );
    const beepsDelta =
        (await page.evaluate(() => window.testBeeps.length)) -
        beepsBeforeSecondGoal;
    assert.ok(
        beepsDelta >= 2 && beepsDelta <= 4,
        'Os bipes não são repetidos durante a contagem',
    );
    await page.screenshot({
        path: `${shots}/07-placar-contagem-apos-gol-paisagem.png`,
        fullPage: true,
    });
    await page.reload();
    await page
        .locator('[data-test="contagem-gol"]')
        .waitFor({ timeout: 10000 });
    assert.equal(
        await page.locator('[data-test="placar-casa"]').innerText(),
        '2',
    );
    await page.waitForFunction(
        () => document.querySelector('[data-test="contagem-gol"]') === null,
    );
    await page.getByRole('button', { name: 'Desfazer gol' }).click();
    assert.equal(
        await page.locator('[data-test="placar-casa"]').innerText(),
        '1',
    );
    await page.locator('[data-test="gol-fora"]').click();
    await page.locator('[data-scorer-id]').last().click();
    await page.locator('[data-test="sem-assistencia"]').click();
    assert.equal(
        await page.locator('[data-test="placar-fora"]').innerText(),
        '1',
    );
    await page.getByRole('button', { name: 'Desfazer gol' }).click();
    assert.equal(
        await page.locator('[data-test="placar-fora"]').innerText(),
        '0',
    );
    await page.getByRole('button', { name: 'Salvar partida' }).click();
    await page.waitForURL(/\/partidas\/\d+$/);
    assert.equal(await page.getByText('Partida salva').count(), 1);
    await page.screenshot({
        path: `${shots}/04-partida-salva.png`,
        fullPage: true,
    });
    await page.goto(`${base}/partidas`);
    assert.equal(
        (await page.locator('a[href^="/partidas/"]').count()) >= 1,
        true,
    );
    await page.goto(`${base}/estatisticas`);
    const scorerStats = page.locator(`tbody tr[data-player-id="${scorerId}"]`);
    assert.equal(
        await scorerStats.locator('td').nth(2).innerText(),
        String(goalsBefore + 1),
    );
    assert.equal(await scorerStats.locator('td').nth(3).innerText(), '0');
    if (errors.length) throw new Error(errors.join('\n'));
    console.log(
        'E2E OK: checkbox, cards sem estrelas, cinco bipes, apito, gols com contagem, F5, desfazer, salvar e estatísticas.',
    );
} finally {
    await browser.close();
}
