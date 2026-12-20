import { chromium } from '@playwright/test';
import assert from 'node:assert/strict';
import { mkdirSync, readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { resolveChromePath } from './chromePath.mjs';

const base = process.env.APP_URL || 'http://127.0.0.1:8000';
const demoEmail = process.env.HOCKEY_DEMO_EMAIL || 'demo@naquadra.test';
const demoPassword = process.env.HOCKEY_DEMO_PASSWORD;
const screenshots = process.env.CHAMPIONSHIP_SCREENSHOT_DIR || '/tmp/hockey-championships-shots';

if (!demoPassword) {
    throw new Error('Defina HOCKEY_DEMO_PASSWORD antes de rodar o E2E de campeonatos.');
}

mkdirSync(screenshots, { recursive: true });

const browser = await chromium.launch({
    executablePath: resolveChromePath(),
    headless: true,
    args: ['--no-sandbox'],
});
let page;

function postResponse(path) {
    return (response) =>
        new URL(response.url()).pathname === path &&
        response.request().method() === 'POST';
}

async function createTeam(name, shortName, logo) {
    await page.locator('[data-test="nova-equipe"]').click();
    const modal = page.locator('form').filter({ has: page.getByText('Inscrever equipe') });
    await modal.locator('input[name="name"]').fill(name);
    await modal.locator('input[name="short_name"]').fill(shortName);
    if (logo) {
        await modal.locator('input[type="file"]').setInputFiles({
            name: 'escudo.png',
            mimeType: 'image/png',
            buffer: readFileSync(fileURLToPath(new URL('./jogador.png', import.meta.url))),
        });
    }
    const request = page.waitForResponse((response) =>
        postResponse(new URL(page.url()).pathname + '/equipes')(response),
    );
    await modal.locator('[data-test="salvar-equipe"]').click();
    await request;
    await page.locator(`[data-team-id]`).filter({ hasText: name }).waitFor();
}

async function addPlayer(teamId, name, number) {
    await page.locator(`[data-test="adicionar-jogador-${teamId}"]`).click();
    const modal = page.locator('form').filter({ has: page.getByText('Inscrever jogador') });
    await modal.locator('input[name="name"]').fill(name);
    await modal.locator('input[name="jersey_number"]').fill(String(number));
    await modal.locator('select[name="position"]').selectOption('forward');
    const request = page.waitForResponse((response) =>
        response.request().method() === 'POST' &&
        /\/equipes\/\d+\/jogadores$/.test(new URL(response.url()).pathname),
    );
    await modal.locator('[data-test="salvar-jogador-campeonato"]').click();
    await request;
    await page.locator(`[data-team-id="${teamId}"]`).getByText(name).waitFor();
    return Number(await page.locator(`[data-team-id="${teamId}"] [data-championship-player-id]`).first().getAttribute('data-championship-player-id'));
}

async function jsonMutation(path, body) {
    return page.evaluate(async ({ path, body }) => {
        const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute('content');
        const response = await fetch(path, {
            method: 'POST',
            credentials: 'same-origin',
            headers: {
                Accept: 'application/json',
                'Content-Type': 'application/json',
                ...(csrf ? { 'X-CSRF-TOKEN': csrf } : {}),
            },
            body: JSON.stringify(body),
        });
        if (!response.ok) throw new Error(`${path}: HTTP ${response.status} ${await response.text()}`);
        return response.headers.get('content-type')?.includes('application/json')
            ? response.json()
            : null;
    }, { path, body });
}

async function playWinViaLiveUI(championshipId, gameId, side, scorerId) {
    await page.locator(`[data-test="abrir-jogo-${gameId}"]`).click();
    await page.waitForURL(`**/campeonatos/${championshipId}/jogos/${gameId}`);
    await page.locator('[data-test="placar-campeonato"]').waitFor();

    // Iniciar partida via modal real.
    await page.locator('[data-test="iniciar-jogo"]').click();
    const startReq = page.waitForResponse(postResponse(`/campeonatos/${championshipId}/jogos/${gameId}/iniciar`));
    await page.locator('[data-test="confirmar-iniciar-jogo"]').click();
    await startReq;

    // Registrar gol via modal real (autor -> sem assistência).
    const goalButton = side === 'home' ? '[data-test="gol-casa"]' : '[data-test="gol-fora"]';
    await page.locator(goalButton).waitFor();
    await page.locator(goalButton).click();
    await page.locator(`[data-scorer-id="${scorerId}"]`).click();
    const goalReq = page.waitForResponse(postResponse(`/campeonatos/${championshipId}/jogos/${gameId}/gols`));
    await page.locator('[data-test="sem-assistencia"]').click();
    await goalReq;

    const scoreLocator = side === 'home' ? '[data-test="placar-casa"]' : '[data-test="placar-fora"]';
    await page.waitForFunction(
        (sel) => document.querySelector(sel)?.textContent?.trim() === '1',
        scoreLocator,
    );

    // Finalizar partida via modal real.
    await page.locator('[data-test="finalizar-jogo"]').click();
    const finishReq = page.waitForResponse(postResponse(`/campeonatos/${championshipId}/jogos/${gameId}/finalizar`));
    await page.locator('[data-test="confirmar-finalizar-jogo"]').click();
    await finishReq;
    await page.locator('[data-test="abrir-reabrir-jogo"]').waitFor();

    // Voltar para a gestão do campeonato.
    await page.locator('[data-test="voltar-campeonato"]').click();
    await page.waitForURL(`**/campeonatos/${championshipId}`);
}

async function playWin(championshipId, gameId, side, scorerId) {
    await jsonMutation(`/campeonatos/${championshipId}/jogos/${gameId}/iniciar`, {});
    const goal = await jsonMutation(`/campeonatos/${championshipId}/jogos/${gameId}/gols`, {
        side, scorer_id: scorerId, period: 1, is_overtime: false,
        elapsed_seconds: 10, remaining_seconds: 590,
    });
    assert.equal(goal[`${side}_regular_score`], 1, `gol do vencedor no jogo ${gameId}`);
    const finished = await jsonMutation(`/campeonatos/${championshipId}/jogos/${gameId}/finalizar`, {});
    assert.equal(finished.status, 'finished', `finalização do jogo ${gameId}`);
    return finished.winner_team_id;
}

async function assertAnonymousPNG(requestCtx, imgUrl, label) {
    const res = await requestCtx.get(imgUrl);
    assert.equal(res.status(), 200, `${label} deve retornar 200`);
    assert.equal(res.headers()['content-type'], 'image/png', `${label} deve retornar image/png`);
    assert.ok((res.headers()['cache-control'] ?? '').includes('max-age=300'), `${label} deve ter max-age=300`);
    assert.equal(res.headers()['x-content-type-options'], 'nosniff', `${label} deve enviar nosniff`);
    assert.equal(res.headers()['set-cookie'], undefined, `${label} (Bare) não deve enviar Set-Cookie`);
    const buf = await res.body();
    assert.deepEqual(
        Array.from(buf.subarray(0, 8)),
        [0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a],
        `${label} deve ter assinatura PNG válida`,
    );
}

try {
    const ownerContext = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    const guestContext = await browser.newContext({ viewport: { width: 1280, height: 900 } });
    page = await ownerContext.newPage();
    const guestPage = await guestContext.newPage();
    page.setDefaultTimeout(10_000);
    guestPage.setDefaultTimeout(10_000);

    const consoleErrors = [];
    const guestConsoleErrors = [];
    const guestPageErrors = [];
    page.on('console', (message) => {
        if (message.type() === 'error') consoleErrors.push(message.text());
    });
    page.on('pageerror', (error) => consoleErrors.push(error.message));
    guestPage.on('console', (message) => {
        if (message.type() === 'error') guestConsoleErrors.push(message.text());
    });
    guestPage.on('pageerror', (error) => guestPageErrors.push(error.message));

    await page.goto(`${base}/login`);
    await page.locator('#email').fill(demoEmail);
    await page.locator('#password').fill(demoPassword);
    await page.locator('[data-test="entrar"]').click();
    await page.waitForURL('**/jogadores');

    await page.goto(`${base}/campeonatos`);
    await page.locator('[data-test="novo-campeonato"]').click();
    await page.locator('input[name="name"]').fill('Copa Playwright');
    await page.locator('input[name="city"]').fill('São Paulo');
    const create = page.waitForResponse(postResponse('/campeonatos'));
    await page.locator('[data-test="salvar-campeonato"]').click();
    await create;
    await page.waitForURL('**/campeonatos/*');

    await createTeam('Lobos HC', 'LOB', true);
    await createTeam('Tigres HC', 'TIG', false);
    await createTeam('Falcões HC', 'FAL', false);
    await createTeam('Ursos HC', 'URS', false);
    assert.equal(await page.locator('[data-team-id]').count(), 4, 'quatro equipes inscritas');
    assert.equal(await page.locator('[data-team-id]').first().locator('img').count(), 1, 'o PNG do escudo deve ser exibido');

    const teamsBeforePlayers = await page.locator('[data-team-id]').evaluateAll((nodes) =>
        nodes.map((node) => ({ id: Number(node.dataset.teamId), name: node.querySelector('h3')?.textContent?.trim() })),
    );
    const playerByTeam = new Map();
    const playerNameByTeam = new Map();
    for (const [index, team] of teamsBeforePlayers.entries()) {
        const playerName = `Atleta ${index + 1}`;
        playerByTeam.set(team.id, await addPlayer(team.id, playerName, index + 1));
        playerNameByTeam.set(team.id, playerName);
    }

    await page.locator('[data-test="tab-regras"]').click();
    await page.locator('input[name="groups_count"]').fill('1');
    await page.locator('input[name="points_win"]').fill('4');
    await page.locator('input[name="points_draw"]').fill('1');
    const rules = page.waitForResponse((response) =>
        response.request().method() === 'PATCH' && /\/campeonatos\/\d+\/regras$/.test(new URL(response.url()).pathname),
    );
    await page.locator('[data-test="salvar-regras"]').click();
    await rules;

    await page.reload();
    await page.locator('[data-test="tab-grupos"]').click();
    await page.locator('[data-test="abrir-sorteio-grupos"]').click();
    const draw = page.waitForResponse((response) =>
        postResponse(new URL(page.url()).pathname + '/sorteio')(response),
    );
    await page.locator('[data-test="confirmar-sorteio-grupos"]').click();
    await draw;
    await page.locator('[data-test^="abrir-jogo-"]').first().waitFor();

    const championshipId = Number(new URL(page.url()).pathname.split('/').at(-1));
    const groupGameIds = await page.locator('[data-test^="abrir-jogo-"]').evaluateAll((nodes) =>
        nodes.map((node) => Number(node.getAttribute('data-test').replace('abrir-jogo-', ''))),
    );
    assert.equal(groupGameIds.length, 6, 'turno único de quatro equipes deve gerar seis jogos');
    const teamByName = new Map(teamsBeforePlayers.map((team) => [team.name, team]));
    const teamRank = new Map(teamsBeforePlayers.map((team, index) => [team.id, index]));
    const expectedPoints = new Map(teamsBeforePlayers.map((team) => [team.id, 0]));

    const firstGameId = groupGameIds[0];
    let firstGameScorerName = '';

    for (const [idx, gameId] of groupGameIds.entries()) {
        const homeName = await page.locator(`[data-game-id="${gameId}"] span.truncate`).first().innerText();
        const awayName = await page.locator(`[data-game-id="${gameId}"] span.truncate`).nth(1).innerText();
        const homeTeam = teamByName.get(homeName);
        const awayTeam = teamByName.get(awayName);
        assert.ok(homeTeam && awayTeam, `equipes do jogo ${gameId} devem ser conhecidas`);
        const winner = teamRank.get(homeTeam.id) < teamRank.get(awayTeam.id) ? homeTeam : awayTeam;
        const winnerSide = winner.id === homeTeam.id ? 'home' : 'away';

        if (idx === 0) {
            firstGameScorerName = playerNameByTeam.get(winner.id);
            await playWinViaLiveUI(championshipId, gameId, winnerSide, playerByTeam.get(winner.id));
            await page.locator('[data-test="tab-grupos"]').click();
            expectedPoints.set(winner.id, expectedPoints.get(winner.id) + 4);
        } else {
            const winnerTeamId = await playWin(championshipId, gameId, winnerSide, playerByTeam.get(winner.id));
            assert.equal(winnerTeamId, winner.id, `vencedor do jogo ${gameId}`);
            expectedPoints.set(winnerTeamId, expectedPoints.get(winnerTeamId) + 4);
        }
    }

    await page.reload();
    await page.locator('[data-test="tab-grupos"]').click();
    for (const [teamId, points] of expectedPoints) {
        assert.equal(
            await page.locator(`[data-standing-team-id="${teamId}"]`).locator('td').nth(2).innerText(),
            String(points),
            `pontos renderizados para a equipe ${teamId}`,
        );
    }

    await page.locator('[data-test="tab-mata-mata"]').click();
    await page.locator('[data-test="abrir-gerar-mata-mata"]').click();
    const bracket = page.waitForResponse((response) =>
        postResponse(new URL(page.url()).pathname + '/gerar-mata-mata')(response),
    );
    await page.locator('[data-test="confirmar-gerar-mata-mata"]').click();
    await bracket;
    await page.reload();
    await page.locator('[data-test="tab-mata-mata"]').click();
    assert.match(
        await page.locator('[data-test="abrir-gerar-mata-mata"]').innerText(),
        /Atualizar chave do mata-mata/,
        'a chave do mata-mata deve ser gerada',
    );
    await page.getByText('Chaveamento do mata-mata').waitFor();

    // Fase 11: Ativar link público do campeonato, visitar páginas públicas e validar imagens OG + revogação.
    const activateReq = page.waitForResponse(postResponse(`/campeonatos/${championshipId}/link-publico`));
    await page.getByRole('button', { name: 'Ativar link público' }).click();
    await activateReq;

    const publicUrlInput = page.locator('input[aria-label="URL do link público"]');
    await publicUrlInput.waitFor();
    const publicChampUrl = await publicUrlInput.inputValue();
    assert.ok(
        publicChampUrl.startsWith(`${base}/p/campeonatos/`),
        `URL pública do campeonato deve apontar para /p/campeonatos/, veio: ${publicChampUrl}`,
    );

    // Visitante anônimo abre /p/campeonatos/{token}.
    const guestShowRes = await guestPage.goto(publicChampUrl);
    assert.equal(guestShowRes?.status(), 200, 'Página pública do campeonato deve responder 200');
    await guestPage.getByRole('heading', { name: 'Copa Playwright', level: 1 }).waitFor();
    await guestPage.getByText('Grupo A').waitFor();
    assert.equal(await guestPage.getByRole('button', { name: 'Ativar link público' }).count(), 0, 'Sem controles de gestão na página pública');

    const champOgImage = await guestPage.locator('meta[property="og:image"]').getAttribute('content');
    const champTwitterImage = await guestPage.locator('meta[name="twitter:image"]').getAttribute('content');
    assert.equal(champOgImage, `${publicChampUrl}/imagem.png`, 'og:image do campeonato deve apontar para /imagem.png');
    assert.equal(champTwitterImage, `${publicChampUrl}/imagem.png`, 'twitter:image do campeonato deve apontar para /imagem.png');
    await assertAnonymousPNG(guestContext.request, champOgImage, 'Imagem OG do campeonato');

    // Visitante anônimo abre /p/campeonatos/{token}/jogos/{firstGameId}.
    const publicGameUrl = `${publicChampUrl}/jogos/${firstGameId}`;
    const guestGameRes = await guestPage.goto(publicGameUrl);
    assert.equal(guestGameRes?.status(), 200, 'Página pública do jogo deve responder 200');
    await guestPage.getByText('Linha do tempo de gols').waitFor();
    await guestPage.getByText(`Gol de ${firstGameScorerName}`).waitFor();

    const gameOgImage = await guestPage.locator('meta[property="og:image"]').getAttribute('content');
    const gameTwitterImage = await guestPage.locator('meta[name="twitter:image"]').getAttribute('content');
    assert.equal(gameOgImage, `${publicGameUrl}/imagem.png`, 'og:image do jogo deve apontar para /imagem.png');
    assert.equal(gameTwitterImage, `${publicGameUrl}/imagem.png`, 'twitter:image do jogo deve apontar para /imagem.png');
    await assertAnonymousPNG(guestContext.request, gameOgImage, 'Imagem OG do jogo de campeonato');

    assert.deepEqual(guestPageErrors, [], `pageerrors no visitante público: ${guestPageErrors.join('\n')}`);
    assert.deepEqual(guestConsoleErrors, [], `console errors no visitante público: ${guestConsoleErrors.join('\n')}`);

    // Dono regenera o link público: link anterior vira 404, novo vira 200.
    await page.getByRole('button', { name: 'Gerar novo link' }).click();
    const regenReq = page.waitForResponse(postResponse(`/campeonatos/${championshipId}/link-publico/regenerar`));
    await page.locator('[data-test="confirm-accept"]').click();
    await regenReq;
    await page.waitForFunction(
        (oldUrl) => document.querySelector('input[aria-label="URL do link público"]')?.value !== oldUrl,
        publicChampUrl,
    );
    const regeneratedUrl = await publicUrlInput.inputValue();
    assert.notEqual(regeneratedUrl, publicChampUrl, 'Regenerar deve trocar a URL pública');
    assert.equal((await guestContext.request.get(publicChampUrl)).status(), 404, 'Link antigo deve retornar 404');
    assert.equal((await guestContext.request.get(champOgImage)).status(), 404, 'Imagem antiga deve retornar 404');
    assert.equal((await guestContext.request.get(regeneratedUrl)).status(), 200, 'Link regenerado deve retornar 200');

    // Dono desativa o link público: link regenerado e imagens retornam 404.
    await page.getByRole('button', { name: 'Desativar', exact: true }).click();
    const disableReq = page.waitForResponse((response) =>
        new URL(response.url()).pathname === `/campeonatos/${championshipId}/link-publico` &&
        response.request().method() === 'DELETE',
    );
    await page.locator('[data-test="confirm-accept"]').click();
    await disableReq;
    await page.getByRole('button', { name: 'Ativar link público' }).waitFor();

    assert.equal((await guestContext.request.get(regeneratedUrl)).status(), 404, 'Link desativado deve retornar 404');
    assert.equal((await guestContext.request.get(`${regeneratedUrl}/imagem.png`)).status(), 404, 'Imagem desativada deve retornar 404');
    assert.equal((await guestContext.request.get(`${regeneratedUrl}/jogos/${firstGameId}`)).status(), 404, 'Jogo desativado deve retornar 404');
    assert.equal((await guestContext.request.get(`${regeneratedUrl}/jogos/${firstGameId}/imagem.png`)).status(), 404, 'Imagem do jogo desativado deve retornar 404');

    assert.deepEqual(consoleErrors, [], `erros de console: ${consoleErrors.join('\n')}`);
    console.log('E2E campeonatos + GameLive + público OK.');
} catch (error) {
    if (page) {
        await page.screenshot({
            path: `${screenshots}/championships-failure-${Date.now()}.png`,
            fullPage: true,
        }).catch(() => {});
    }
    throw error;
} finally {
    await browser.close();
}
