// Plain-language view module for visualizing ReadStateSync.tla.
export const title = "Zeta Cross-Device Read-State Sync";

export const colors = {
  idle: "teal",
  unread: "orange",
  syncing: "blue",
  offline: "purple",
  converged: "tan",
  violation: "pink",
};

function clientIds(v) {
  return Object.keys(v.watchOnline).sort();
}

function anyBrokenItems(v) {
  if (v.hostSeenAt > v.maxJustifiedItems) return true;
  for (const c of clientIds(v)) {
    if (v.clientSeenAt[c] > v.maxJustifiedItems || v.pendingRead[c] > v.maxJustifiedItems) {
      return true;
    }
  }
  return false;
}

function anyStrandedAfterErr(v) {
  if (v.transientErrsUsed <= 0) return false;
  for (const c of clientIds(v)) {
    if (v.pendingRead[c] > 0 && v.inFlight[c] === 0 && v.chatOnline[c] && !v.retryArmed[c]) {
      return true;
    }
  }
  return false;
}

function anyRetryArmed(v) {
  return clientIds(v).some((c) => v.retryArmed[c]);
}

function anyOffline(v) {
  return clientIds(v).some((c) => !v.watchOnline[c] || !v.chatOnline[c]);
}

function anyInFlight(v) {
  return clientIds(v).some((c) => v.inFlight[c] > 0);
}

function anyPending(v) {
  return clientIds(v).some((c) => v.pendingRead[c] > 0);
}

export const state = (v) => {
  const cs = clientIds(v);

  if (anyStrandedAfterErr(v)) {
    return "Local read stranded after RPC error";
  }
  if (anyBrokenItems(v)) {
    return "Marked read before reply arrived";
  }
  if (v.hostTurnEnd === 0) {
    return anyOffline(v) ? "Idle (channel offline)" : "Idle";
  }

  const hostRead = v.hostSeenAt >= v.hostTurnEnd;
  const allMatched = cs.every(
    (c) =>
      v.clientTurnEnd[c] === v.hostTurnEnd &&
      v.clientSeenAt[c] === v.hostSeenAt &&
      v.pendingRead[c] === 0 &&
      v.inFlight[c] === 0
  );

  if (hostRead) {
    if (allMatched && !anyOffline(v)) {
      return "Read and converged on all devices";
    }
    if (anyOffline(v)) {
      return "Read on host, device reconnecting";
    }
    return "Read on host, syncing to devices";
  }

  if (anyInFlight(v)) {
    return anyOffline(v)
      ? "Mark-read in flight (watch offline)"
      : "Mark-read sent, awaiting host";
  }
  if (anyRetryArmed(v)) {
    return "Mark-read retry scheduled";
  }
  if (anyPending(v)) {
    return "Read queued locally, awaiting reconnect";
  }
  if (anyOffline(v)) {
    return "New reply on host (device offline)";
  }

  const anyNotified = cs.some((c) => v.clientTurnEnd[c] >= v.hostTurnEnd);
  if (!anyNotified) {
    return "New reply on host, watch update queued";
  }
  const allItemsDelivered = cs.every((c) => v.convItemsTurn[c] >= v.hostTurnEnd);
  if (allItemsDelivered) {
    return "Unread on device (reply delivered)";
  }
  return "Unread on device (reply still syncing)";
};

export const group = (v) => {
  if (anyBrokenItems(v) || anyStrandedAfterErr(v)) return "violation";
  if (v.hostTurnEnd === 0) return anyOffline(v) ? "offline" : "idle";
  const cs = clientIds(v);
  const hostRead = v.hostSeenAt >= v.hostTurnEnd;
  const allMatched = cs.every(
    (c) =>
      v.clientTurnEnd[c] === v.hostTurnEnd &&
      v.clientSeenAt[c] === v.hostSeenAt &&
      v.pendingRead[c] === 0 &&
      v.inFlight[c] === 0
  );
  if (hostRead && allMatched && !anyOffline(v)) return "converged";
  if (anyOffline(v)) return "offline";
  if (anyInFlight(v) || anyPending(v) || hostRead) return "syncing";
  return "unread";
};

export const step = (action, from, to) => {
  switch (action) {
    case "HostFinishTurn":
      return "host finishes a turn";
    case "HostStoppedTurn":
      return null;
    case "HostApplyMarkRead":
      return "host records read watermark";
    case "ClientRecvWatch": {
      const regressed = clientIds(from).some(
        (c) => to.clientSeenAt[c] < from.clientSeenAt[c]
      );
      if (regressed) {
        return "stale reconnect snapshot rolls back confirmed read";
      }
      if (to.hostSeenAt >= to.hostTurnEnd && to.hostTurnEnd > 0) {
        return "device receives read sync";
      }
      return "device receives unread watch update";
    }
    case "ClientRecvConvState":
      if (anyBrokenItems(to) && !anyBrokenItems(from)) {
        return "state update triggers auto-read before items arrive";
      }
      if (anyInFlight(to) && !anyInFlight(from)) {
        return "turn watermark arrives after items and auto-marks read";
      }
      return "turn watermark arrives";
    case "ClientRecvConvItems":
      if (anyInFlight(to) && !anyInFlight(from)) {
        return "reply items arrive and auto-mark read";
      }
      return "reply items arrive";
    case "ClientMarkOpened":
      return "conversation finishes reopening";
    case "ClientFinishMarkRead":
      if (anyStrandedAfterErr(to)) {
        return "failed RPC clears in-flight without retry";
      }
      if (anyRetryArmed(to) && !anyRetryArmed(from)) {
        return "failed RPC schedules backoff retry";
      }
      return "device receives mark-read confirmation";
    case "ClientRetryPendingRead":
      return "retry timer resends pending read";
    case "ClientToggleViewing": {
      if (anyInFlight(to) && !anyInFlight(from)) {
        return "user views bottom and auto-marks read";
      }
      const becameViewing = clientIds(from).some(
        (c) => !from.viewing[c] && to.viewing[c]
      );
      return becameViewing
        ? "user focuses bottom of chat"
        : "user scrolls up or leaves chat";
    }
    case "ClientManualMarkSeen":
      return "user manually marks read";
    case "ClientDisconnectWatch":
      return "watch channel disconnects";
    case "ClientReconnectWatch":
      return "watch channel reconnects with full snapshot";
    case "ClientDisconnectChat":
      return "chat channel disconnects";
    case "ClientReconnectChat":
      return "chat channel reconnects and flushes pending reads";
    case "ClientTransientRpcFail":
      return "mark-read RPC fails transiently";
    case "QuiescentDone":
      return null;
    default:
      return action;
  }
};
