let currentLeaderNode = null;
let refreshInterval = null;
let fetchInProgress = false;
let lastStates = {}; // Cache last known states

// Fetch and display node states
async function fetchNodeStates() {
    // Skip if previous fetch is still running
    if (fetchInProgress) {
        console.log('Previous fetch still in progress, skipping...');
        return;
    }
    
    fetchInProgress = true;
    try {
        // Add timeout to fetch request
        const controller = new AbortController();
        const timeoutId = setTimeout(() => controller.abort(), 8000); // 8 second timeout
        
        const response = await fetch('/api/states', {
            signal: controller.signal
        });
        clearTimeout(timeoutId);
        
        const states = await response.json();
        
        // Use requestAnimationFrame for smooth, non-blocking updates
        requestAnimationFrame(() => {
            updateHeader(states);
            renderNodesOptimized(states);
        });
    } catch (error) {
        if (error.name === 'AbortError') {
            console.error('Fetch timeout - dashboard might be slow');
            document.getElementById('cluster-status').textContent = 'Loading... (slow response)';
            document.getElementById('cluster-status').style.color = '#ff9800';
        } else {
            console.error('Failed to fetch node states:', error);
            document.getElementById('cluster-status').textContent = 'Error: Cannot connect to dashboard';
            document.getElementById('cluster-status').style.color = '#dc3545';
        }
    } finally {
        fetchInProgress = false;
    }
}

function updateHeader(states) {
    const onlineCount = states.filter(n => n.online).length;
    const totalCount = states.length;
    
    const leader = states.find(n => n.is_leader);
    const clusterStatus = document.getElementById('cluster-status');
    
    if (leader) {
        clusterStatus.textContent = `Cluster: ${onlineCount}/${totalCount} nodes online | Leader: ${leader.node_id}`;
        clusterStatus.style.color = '#28a745';
        
        // Show controls for leader
        document.getElementById('leader-controls').style.display = 'flex';
        currentLeaderNode = leader.node_id;
        
        // Update round number
        document.getElementById('current-round').textContent = `Round: ${leader.current_round}`;
    } else {
        clusterStatus.textContent = `Cluster: ${onlineCount}/${totalCount} nodes online | No Leader`;
        clusterStatus.style.color = '#dc3545';
        document.getElementById('leader-controls').style.display = 'none';
        currentLeaderNode = null;
        document.getElementById('current-round').textContent = 'Round: -';
    }
}

// Optimized rendering - only update changed nodes
function renderNodesOptimized(states) {
    const grid = document.getElementById('nodes-grid');
    
    // Sort: leader first, then online, then offline
    states.sort((a, b) => {
        if (a.is_leader) return -1;
        if (b.is_leader) return 1;
        if (a.online && !b.online) return -1;
        if (!a.online && b.online) return 1;
        return a.node_id.localeCompare(b.node_id);
    });
    
    // Check if we need to rebuild the entire grid
    const currentNodeIds = Array.from(grid.children).map(card => card.dataset.nodeId);
    const newNodeIds = states.map(s => s.node_id);
    
    // If node list changed, rebuild entire grid
    if (currentNodeIds.length !== newNodeIds.length || 
        !currentNodeIds.every((id, i) => id === newNodeIds[i])) {
        grid.innerHTML = '';
        const fragment = document.createDocumentFragment();
        states.forEach(node => {
            const card = createNodeCard(node);
            fragment.appendChild(card);
        });
        grid.appendChild(fragment);
        
        // Update cache
        states.forEach(node => {
            lastStates[node.node_id] = JSON.stringify(node);
        });
        return;
    }
    
    // Otherwise, update only changed cards
    states.forEach((node, index) => {
        const lastState = lastStates[node.node_id];
        const currentState = JSON.stringify(node);
        
        // Only update if state changed
        if (lastState !== currentState) {
            const card = grid.children[index];
            if (card) {
                updateNodeCard(card, node);
                lastStates[node.node_id] = currentState;
            }
        }
    });
}

// Update existing card without recreating
function updateNodeCard(card, node) {
    // Update classes
    card.className = 'node-card';
    if (node.is_leader) {
        card.classList.add('leader');
    } else if (!node.online) {
        card.classList.add('offline');
    }
    
    // Update badge
    const badge = card.querySelector('.node-badge');
    if (badge) {
        badge.className = 'node-badge';
        if (!node.online) {
            badge.classList.add('badge-offline');
            badge.textContent = 'Offline';
        } else if (node.is_leader) {
            badge.classList.add('badge-leader');
            badge.textContent = 'Leader';
        } else {
            badge.classList.add('badge-follower');
            badge.textContent = 'Follower';
        }
    }
    
    // Update node info
    const nodeInfo = card.querySelector('.node-info');
    if (nodeInfo && node.online) {
        const marketHistoryHtml = node.market_history && node.market_history.length > 0
            ? `<div class="market-history">
                 <div class="market-history-title">Market History (last ${Math.min(5, node.market_history.length)} prices):</div>
                 <div class="market-prices">${node.market_history.slice(-5).map(p => p.toFixed(2)).join(', ')}</div>
               </div>`
            : '';
        
        nodeInfo.innerHTML = `
            <div class="info-row">
                <span class="info-label">Address:</span>
                <span class="info-value">${node.address}</span>
            </div>
            <div class="info-row">
                <span class="info-label">Round:</span>
                <span class="info-value">${node.current_round}</span>
            </div>
            <div class="info-row">
                <span class="info-label">GPU Available:</span>
                <span class="info-value">${node.gpu_available.toFixed(2)}</span>
            </div>
            <div class="info-row">
                <span class="info-label">CPU Available:</span>
                <span class="info-value">${node.cpu_available.toFixed(2)}</span>
            </div>
            <div class="info-row">
                <span class="info-label">Battery:</span>
                <span class="info-value">${(node.battery_level * 100).toFixed(0)}%</span>
            </div>
            <div class="info-row">
                <span class="info-label">Energy Cost:</span>
                <span class="info-value">$${node.energy_cost.toFixed(2)}/kWh</span>
            </div>
            <div class="info-row">
                <span class="info-label">Token Balance:</span>
                <span class="info-value">$${node.token_balance.toFixed(2)}</span>
            </div>
            <div class="info-row">
                <span class="info-label">Tasks:</span>
                <span class="info-value">${node.task_count}</span>
            </div>
            <div class="raft-state">Raft: ${node.raft_state}</div>
            ${marketHistoryHtml}
        `;
    } else if (nodeInfo && !node.online) {
        nodeInfo.innerHTML = `
            <div class="info-row">
                <span class="info-label">Address:</span>
                <span class="info-value">${node.address}</span>
            </div>
            <div class="info-row">
                <span class="info-label status-offline">Status:</span>
                <span class="info-value status-offline">Cannot connect</span>
            </div>
        `;
    }
}

function renderNodes(states) {
    const grid = document.getElementById('nodes-grid');
    grid.innerHTML = '';
    
    // Sort: leader first, then online, then offline
    states.sort((a, b) => {
        if (a.is_leader) return -1;
        if (b.is_leader) return 1;
        if (a.online && !b.online) return -1;
        if (!a.online && b.online) return 1;
        return a.node_id.localeCompare(b.node_id);
    });
    
    states.forEach(node => {
        const card = createNodeCard(node);
        grid.appendChild(card);
    });
}

function createNodeCard(node) {
    const card = document.createElement('div');
    card.className = 'node-card';
    card.dataset.nodeId = node.node_id; // Store node ID for tracking
    
    if (node.is_leader) {
        card.classList.add('leader');
    } else if (!node.online) {
        card.classList.add('offline');
    }
    
    let badgeClass = 'badge-follower';
    let badgeText = 'Follower';
    
    if (!node.online) {
        badgeClass = 'badge-offline';
        badgeText = 'Offline';
    } else if (node.is_leader) {
        badgeClass = 'badge-leader';
        badgeText = 'Leader';
    }
    
    const marketHistoryHtml = node.online && node.market_history && node.market_history.length > 0
        ? `<div class="market-history">
             <div class="market-history-title">Market History (last ${Math.min(5, node.market_history.length)} prices):</div>
             <div class="market-prices">${node.market_history.slice(-5).map(p => p.toFixed(2)).join(', ')}</div>
           </div>`
        : '';
    
    card.innerHTML = `
        <div class="node-header">
            <div class="node-title">${node.node_id}</div>
            <div class="node-badge ${badgeClass}">${badgeText}</div>
        </div>
        <div class="node-info">
            <div class="info-row">
                <span class="info-label">Address:</span>
                <span class="info-value">${node.address}</span>
            </div>
            ${node.online ? `
                <div class="info-row">
                    <span class="info-label">Round:</span>
                    <span class="info-value">${node.current_round}</span>
                </div>
                <div class="info-row">
                    <span class="info-label">GPU Available:</span>
                    <span class="info-value">${node.gpu_available.toFixed(2)}</span>
                </div>
                <div class="info-row">
                    <span class="info-label">CPU Available:</span>
                    <span class="info-value">${node.cpu_available.toFixed(2)}</span>
                </div>
                <div class="info-row">
                    <span class="info-label">Battery:</span>
                    <span class="info-value">${(node.battery_level * 100).toFixed(0)}%</span>
                </div>
                <div class="info-row">
                    <span class="info-label">Energy Cost:</span>
                    <span class="info-value">$${node.energy_cost.toFixed(2)}/kWh</span>
                </div>
                <div class="info-row">
                    <span class="info-label">Token Balance:</span>
                    <span class="info-value">$${node.token_balance.toFixed(2)}</span>
                </div>
                <div class="info-row">
                    <span class="info-label">Tasks:</span>
                    <span class="info-value">${node.task_count}</span>
                </div>
                <div class="raft-state">Raft: ${node.raft_state}</div>
                ${marketHistoryHtml}
            ` : `
                <div class="info-row">
                    <span class="info-label status-offline">Status:</span>
                    <span class="info-value status-offline">Cannot connect</span>
                </div>
            `}
        </div>
    `;
    
    return card;
}

// Trigger auction round
async function triggerRound() {
    if (!currentLeaderNode) {
        alert('No leader available');
        return;
    }
    
    const btn = document.getElementById('trigger-btn');
    const status = document.getElementById('trigger-status');
    
    btn.disabled = true;
    status.textContent = 'Triggering round...';
    
    try {
        const response = await fetch('/api/trigger-round', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json',
            },
            body: JSON.stringify({
                node_id: currentLeaderNode
            })
        });
        
        if (response.ok) {
            status.textContent = 'Round triggered successfully!';
            status.style.color = '#28a745';
            setTimeout(() => {
                status.textContent = '';
            }, 3000);
        } else {
            const error = await response.text();
            status.textContent = `Error: ${error}`;
            status.style.color = '#dc3545';
        }
    } catch (error) {
        status.textContent = `Error: ${error.message}`;
        status.style.color = '#dc3545';
    } finally {
        btn.disabled = false;
    }
}

// Setup event listeners
document.getElementById('trigger-btn').addEventListener('click', triggerRound);

// Auto-refresh every 3 seconds (increased from 2 for better stability)
refreshInterval = setInterval(fetchNodeStates, 3000);

// Initial fetch
fetchNodeStates();
