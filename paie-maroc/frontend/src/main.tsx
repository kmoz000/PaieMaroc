import React from 'react'
import {createRoot} from 'react-dom/client'
import './style.css'
import App from './App'
import {installInspectionGuard} from './inspection-guard'
import {initTheme} from './theme'
import {installDialogManager} from './dialog-manager'
import {ErrorBoundary} from './error-boundary'
import {installErrorReporting} from './telemetry'

// Before the first render, so the first paint already has the right theme.
initTheme()
// Escape / focus trap / focus return for every modal dialog.
installDialogManager()
// Interface errors go to the local crash log (sent only if opted in).
installErrorReporting()

if (import.meta.env.PROD) {
    installInspectionGuard()
}

const container = document.getElementById('root')

const root = createRoot(container!)

root.render(
    <React.StrictMode>
        <ErrorBoundary>
            <App/>
        </ErrorBoundary>
    </React.StrictMode>
)
