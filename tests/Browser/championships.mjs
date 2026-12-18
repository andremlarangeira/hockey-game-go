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
    // A página GameLive e seu botão existem, mas a rota GET foi adiada para a
    // fase 11. Enquanto isso, exercitamos os mutadores pela página atual com
    // o CSRF real da sessão, como faria a interface ao vivo.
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

try {
    page = await browser.newPage({ viewport: { width: 1280, height: 900 } });
    page.setDefaultTimeout(10_000);
    const consoleErrors = [];
    page.on('console', (message) => {
        if (message.type() === 'error') consoleErrors.push(message.text());
    });
    page.on('pageerror', (error) => consoleErrors.push(error.message));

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
    for (const [index, team] of teamsBeforePlayers.entries()) {
        playerByTeam.set(team.id, await addPlayer(team.id, `Atleta ${index + 1}`, index + 1));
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
    for (const gameId of groupGameIds) {
        const homeName = await page.locator(`[data-game-id="${gameId}"] span.truncate`).first().innerText();
        const awayName = await page.locator(`[data-game-id="${gameId}"] span.truncate`).nth(1).innerText();
        const homeTeam = teamByName.get(homeName);
        const awayTeam = teamByName.get(awayName);
        assert.ok(homeTeam && awayTeam, `equipes do jogo ${gameId} devem ser conhecidas`);
        const winner = teamRank.get(homeTeam.id) < teamRank.get(awayTeam.id) ? homeTeam : awayTeam;
        const winnerSide = winner.id === homeTeam.id ? 'home' : 'away';
        const winnerTeamId = await playWin(championshipId, gameId, winnerSide, playerByTeam.get(winner.id));
        assert.equal(winnerTeamId, winner.id, `vencedor do jogo ${gameId}`);
        expectedPoints.set(winnerTeamId, expectedPoints.get(winnerTeamId) + 4);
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
    assert.deepEqual(consoleErrors, [], `erros de console: ${consoleErrors.join('\n')}`);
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
