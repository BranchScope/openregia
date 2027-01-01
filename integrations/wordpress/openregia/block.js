// The block in the editor. No build step: this is the file that runs.
( function ( wp, o ) {
	const el = wp.element.createElement;
	const { SelectControl, TextControl, ToggleControl, PanelBody, Disabled } = wp.components;
	const fresh = { __next40pxDefaultSize: true, __nextHasNoMarginBottom: true };

	wp.blocks.registerBlockType( 'openregia/station', {
		edit( { attributes: a, setAttributes: set, isSelected } ) {
			const menu = ( key ) => el( SelectControl, { ...fresh, key, label: o.show, value: a.show, options: o.kinds, onChange: ( show ) => set( { show } ) } );
			return el( 'div', wp.blockEditor.useBlockProps(),
				el( wp.blockEditor.InspectorControls, null,
					el( PanelBody, { title: 'OpenRegia' },
						menu( 'side' ),
						el( SelectControl, { ...fresh, label: o.look, value: a.theme, options: o.themes, onChange: ( theme ) => set( { theme } ) } ),
						el( ToggleControl, { __nextHasNoMarginBottom: true, label: o.visitor, help: o.site, checked: a.lang === 'visitor', onChange: ( x ) => set( { lang: x ? 'visitor' : '' } ) } ),
						el( TextControl, { ...fresh, label: o.height, help: o.auto, type: 'number', min: 60, max: 5000, value: a.height, onChange: ( height ) => set( { height } ) } ),
						el( TextControl, { ...fresh, label: o.other, help: o.otherTip, value: a.station, onChange: ( station ) => set( { station: station.trim().toLowerCase() } ) } )
					)
				),
				isSelected && menu( 'here' ),
				el( Disabled, null, el( wp.serverSideRender, { block: 'openregia/station', attributes: a } ) )
			);
		},
		save: () => null,
	} );
} )( window.wp, window.openregiaBlock );
