// The station says how tall its piece of page is, and the frame takes that height: no second scroll bar inside the page.
( function () {
	const frames = () => document.querySelectorAll( 'iframe[data-openregia]' );
	addEventListener( 'message', ( e ) => {
		if ( ! e.data || e.data.openregia !== 'height' ) return;
		for ( const f of frames() )
			if ( f.contentWindow === e.source && new URL( f.src ).origin === e.origin ) f.style.height = Math.min( Math.max( Number( e.data.height ) || 0, 60 ), 20000 ) + 'px';
	} );
	for ( const f of frames() ) f.contentWindow.postMessage( { openregia: 'how tall' }, '*' ); // for the ones that said it before this was here
} )();
